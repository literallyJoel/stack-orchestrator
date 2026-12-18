// Package server is the Stack Orchestrator server: it holds the workspace, runs
// the jobs, compose and git, and serves clients over
// the rpc package's protocol. It runs on the machine the stack runs on, and has
// no user interface of its own.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/checks"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	pluginstore "github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/release"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
)

type Server struct {
	Deps    *Deps
	RPC     *rpc.Server
	tools   *agentTools
	plugins *host.Supervisor
	started time.Time
	stop    func()
	updates *UpdateChecker

	// program is the standalone server's executable, which ServerService.Update
	// replaces, or "" for the app's own server, which updates with the app.
	program string
	// restartOnUpdate restarts the server on the build Update installed; tests
	// replace it. reexec is set when the server stops to run that build in its
	// own place.
	restartOnUpdate func() (string, func())
	reexec          atomic.Bool

	// pluginSettings holds the web plugin's settings, which give users their roles.
	pluginSettings *settings.Store
	// installedPlugins gives the manifests that say which plugin methods are reads.
	installedPlugins *pluginstore.Store
}

// New creates the services for the app folder appDir. stop is called when a
// client asks the server to stop.
func New(appDir string, stop func()) *Server {
	s := &Server{started: time.Now(), stop: stop}
	s.RPC = rpc.NewServer(s.hello)
	// Plugins that forward web users' calls get the events the clients get.
	var forward *coreapi.ForwardAPI
	var pluginEvents *coreapi.EventsAPI
	d := &Deps{AppDir: appDir, Emit: func(name string, data any) {
		s.RPC.Broadcast(name, data)
		if forward != nil {
			forward.Publish(name, data)
		}
		if pluginEvents != nil {
			pluginEvents.Publish(name, data)
		}
	}}
	// The activity log follows the jobs, and sends each item to the clients.
	d.activity = activity.New()
	d.activity.OnAdd = func(it activity.Item) { d.emit(activity.Event, it) }
	d.monitor = newMonitor(d)
	broadcast := d.Emit
	d.Emit = func(name string, data any) {
		// A checkout can change even when the subsequent build or swap fails.
		// Drop the cached commits before dashboards react to the event.
		info, job := data.(jobs.Info)
		job = job && name == jobs.UpdateEvent
		if name == ConfigChangedEvent || (job && info.Status != jobs.Running) {
			d.runningCache.invalidate()
		}
		broadcast(name, data)
		if name == ConfigChangedEvent {
			// The stack's services may have changed, and so what its hook says.
			d.monitor.invalidate()
		}
		if job {
			if it, ok := activity.FromJob(info); ok {
				d.activity.Add(it)
			}
		}
	}
	d.approvals.Emit = d.Emit
	d.Jobs = jobs.NewManager(d.Emit)
	d.Checks = checks.New(d.Jobs)
	s.Deps = d
	s.updates = NewUpdateChecker(release.GitHub, func(info UpdateInfo) { d.Emit(UpdateEvent, info) })
	s.restartOnUpdate = s.restartUpdated
	plugins := pluginstore.Open(appDir)
	pluginSettings := settings.Open(appDir, plugins, settings.Server)
	s.pluginSettings = pluginSettings
	s.installedPlugins = plugins
	s.plugins = host.New(appDir, host.ServerPart, plugins, pluginSettings, d.pick, d.Emit)
	s.tools = &agentTools{d: d, core: newCoreTools(d, s.plugins.API()), plugins: s.plugins}
	approvalService := &ApprovalService{d: d}
	d.plugins = s.plugins
	api := coreapi.New(d.Jobs, pluginSettings, d.root, d.OpenURL, d.Emit)
	d.annotations = api
	api.Register(s.plugins.API())
	api.RegisterLogging(s.plugins.API(), s.plugins, func(id string) (logging.Scope, error) {
		_, _, st, err := d.stackOrActive(id)
		if err != nil || st.ProjectName == "" {
			return logging.Scope{}, errors.New("select a stack in this workspace")
		}
		return logging.Scope{Stack: st.ID, Project: st.ProjectName}, nil
	})
	coreapi.RegisterApprovals(s.plugins.API(), approvalService.request)
	coreapi.NewAgentTools(api, s.tools.declared, approvalService.forAgent, s.tools.run, s.tools.recentAudit).Register(s.plugins.API())
	forward = coreapi.NewForward(api, s.forwardCall)
	forward.Register(s.plugins.API())
	pluginEvents = coreapi.NewEvents(api)
	pluginEvents.Register(s.plugins.API())
	coreapi.NewCompose(api, d.stackProject, d.swaps.Report).Register(s.plugins.API())
	coreapi.NewStacks(api, pluginStacks{d}).Register(s.plugins.API())
	statsService := newStatsService(d, api)
	statsService.plugins.Register(s.plugins.API())
	s.RPC.ConnContext = connContext
	s.RPC.Forward(s.plugins.Call)
	for _, svc := range []any{
		&SettingsService{d: d},
		&WorkspaceService{d: d},
		&StackService{d: d},
		&OverlayService{d: d},
		&JobService{d: d},
		statsService,
		&ActivityService{d: d},
		&FilesService{d: d},
		approvalService,
		&PluginService{d: d, store: plugins, host: s.plugins, settings: pluginSettings, catalogueURL: catalogue.URL},
		&ServerService{s: s},
	} {
		s.RPC.Register(reflect.TypeOf(svc).Elem().Name(), svc)
	}
	return s
}

// connContext tells the command line's calls from the app's, as the command
// line names itself and any other client is the app. It also carries the end of
// the connection, which ends what the client started, such as watching stats.
func connContext(ctx context.Context, caller string) context.Context {
	ctx = context.WithValue(ctx, connDoneKey{}, ctx.Done())
	if caller == string(identity.CLI) {
		return identity.WithCaller(ctx, identity.CLI)
	}
	return identity.WithCaller(ctx, identity.App)
}

// forwardCall runs a web user's call, which the plugin forwarded, if the user's
// role allows it. This is the one place every forwarded call passes, whether
// it is for a server method or a plugin's. Calls that change something, and
// refusals of them, go in the audit log; reads would push agents' actions out
// of the part of it the app shows. The arguments stay out of the log: they may
// hold secrets.
func (s *Server) forwardCall(ctx context.Context, plugin, method string, args []json.RawMessage) (json.RawMessage, error) {
	var result json.RawMessage
	reads := s.reads()
	callCtx, err := s.authorize(ctx, plugin, method, args, reads)
	if err == nil {
		result, err = s.RPC.Call(callCtx, method, args)
	}
	if !reads.allows(method) {
		entry := approvals.AuditEntry{Time: time.Now(), Client: "web", Caller: string(identity.CallerFrom(ctx)), Tool: method, Tier: "web", Result: approvals.ResultOK, Outcome: "ok"}
		if err != nil {
			entry.Result, entry.Outcome = approvals.ResultFailed, "failed: "+err.Error()
		}
		s.Deps.audit(entry)
	}
	return result, err
}

type connDoneKey struct{}

// connDone closes when the connection a call came on ends.
func connDone(ctx context.Context) <-chan struct{} {
	if peer := rpc.PeerFrom(ctx); peer != nil {
		return peer.Done()
	}
	done, _ := ctx.Value(connDoneKey{}).(<-chan struct{})
	return done
}

// CoreAPI serves the plugins' calls to the core: the core API.
func (s *Server) CoreAPI() *rpc.Server { return s.plugins.API() }

// Start starts the plugins, the monitor's background sampling and the check for
// updates.
func (s *Server) Start() {
	s.plugins.Start()
	s.Deps.monitor.Start()
	s.updates.Start()
}

// Stop lets jobs shut down while their plugins are still available.
func (s *Server) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.Deps.Jobs.Shutdown(ctx); err != nil {
		log.Printf("Stopping before all jobs finished: %v", err)
	}
	s.updates.Stop()
	s.Deps.monitor.Stop()
	s.plugins.Stop()
}

func (s *Server) hello() rpc.Hello {
	exe, modTime := executable()
	host, _ := os.Hostname()
	return rpc.Hello{
		Protocol:          rpc.Protocol,
		Version:           Version(),
		Contract:          s.Contract(),
		Host:              host,
		PID:               os.Getpid(),
		Executable:        exe,
		ExecutableModTime: modTime,
		AppDir:            s.Deps.AppDir,
	}
}

// startedExecutable is the binary the server started from, and when it was
// last changed then.
var startedExecutable, startedModTime = func() (string, int64) {
	exe, err := os.Executable()
	if err != nil {
		return "", 0
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	info, err := os.Stat(exe)
	if err != nil {
		return exe, 0
	}
	return exe, info.ModTime().UnixNano()
}()

func executable() (string, int64) { return startedExecutable, startedModTime }

// Contract fingerprints the methods clients call and the events they receive.
// A client works with a server that has the same contract.
func (s *Server) Contract() string {
	var b strings.Builder
	b.WriteString(s.RPC.Describe())
	for _, name := range slices.Sorted(maps.Keys(EventData)) {
		b.WriteString("event " + name + " " + rpc.DescribeType(reflect.TypeOf(EventData[name])) + "\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}

// releaseVersion is set when a release is built, to its version such as 1.4.0.
var releaseVersion string

// ReleaseVersion is the release this build was made for, such as 1.4.0, or ""
// for a development build.
func ReleaseVersion() string { return releaseVersion }

// Version is the build's version: its release, module version, or commit.
func Version() string {
	if releaseVersion != "" {
		return "v" + releaseVersion
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	var rev, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				modified = "-dirty"
			}
		}
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if rev == "" {
		return "dev"
	}
	return rev + modified
}

type ServerService struct{ s *Server }

type ServerInfo struct {
	Version     string    `json:"version"`
	Host        string    `json:"host"`
	AppDir      string    `json:"appDir"`
	StartedAt   time.Time `json:"startedAt"`
	Clients     int       `json:"clients"`
	RunningJobs int       `json:"runningJobs"`
}

func (s *ServerService) Info() ServerInfo {
	host, _ := os.Hostname()
	return ServerInfo{
		Version:     Version(),
		Host:        host,
		AppDir:      s.s.Deps.AppDir,
		StartedAt:   s.s.started,
		Clients:     s.s.RPC.Clients(),
		RunningJobs: s.runningJobs(),
	}
}

// Updates says whether a newer release than this server has been published, as
// the server last found out. Only admins may ask, as they are the ones who can
// update the server.
func (s *ServerService) Updates() UpdateInfo { return s.s.updates.Info() }

// ReleaseNotes reads the changes a browser's admin can preview before updating.
func (s *ServerService) ReleaseNotes(ctx context.Context, plugin, from, to string) ([]release.Note, error) {
	return s.s.updates.client.Notes(ctx, plugin, from, to)
}

func (s *ServerService) runningJobs() int {
	n := 0
	for _, j := range s.s.Deps.Jobs.List() {
		if j.Status == jobs.Running {
			n++
		}
	}
	return n
}

// Stop shuts the server down. Unless force is set, it refuses while jobs are
// running, since stopping would cut them off.
func (s *ServerService) Stop(ctx context.Context, force bool) error {
	if n := s.runningJobs(); n > 0 && !force {
		if n == 1 {
			return errors.New("a job is still running on the server. Wait for it to finish, or cancel it, then try again")
		}
		return errors.New("jobs are still running on the server. Wait for them to finish, or cancel them, then try again")
	}
	if s.s.stop != nil {
		rpc.AfterReply(ctx, s.s.stop)
	}
	return nil
}

// FilesService lets a client browse the server's files, so it can choose a
// workspace folder or compose files on a remote machine.
type FilesService struct{ d *Deps }

type DirEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

type Listing struct {
	// Path is the folder listed, absolute and cleaned.
	Path string `json:"path"`
	// Parent is the folder above it, or empty at the root.
	Parent  string     `json:"parent"`
	Home    string     `json:"home"`
	Entries []DirEntry `json:"entries"`
}

// List lists a folder on the server, folders first. An empty path lists the
// workspace folder, or the home folder before one is chosen.
func (s *FilesService) List(path string) (Listing, error) {
	home, _ := os.UserHomeDir()
	if path == "" {
		if root, err := s.d.root(); err == nil {
			path = root
		} else {
			path = home
		}
	}
	if strings.HasPrefix(path, "~") {
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if !filepath.IsAbs(path) {
		return Listing{}, errors.New("enter a full path, starting with /")
	}
	path = filepath.Clean(path)
	entries, err := os.ReadDir(path)
	if err != nil {
		return Listing{}, err
	}
	out := Listing{Path: path, Home: home, Entries: make([]DirEntry, 0, len(entries))}
	if parent := filepath.Dir(path); parent != path {
		out.Parent = parent
	}
	for _, e := range entries {
		dir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(path, e.Name())); err == nil {
				dir = info.IsDir()
			}
		}
		out.Entries = append(out.Entries, DirEntry{Name: e.Name(), Dir: dir})
	}
	sort.SliceStable(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out, nil
}
