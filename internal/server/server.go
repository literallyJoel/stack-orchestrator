// Package server is the Stack Orchestrator server: it holds the workspace, runs
// the jobs, compose, git and the MCP server for agents, and serves clients over
// the rpc package's protocol. It runs on the machine the stack runs on, and has
// no user interface of its own.
package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

type Server struct {
	Deps    *Deps
	RPC     *rpc.Server
	started time.Time
	stop    func()
}

// New creates the services for the app folder appDir. stop is called when a
// client asks the server to stop.
func New(appDir string, stop func()) *Server {
	s := &Server{started: time.Now(), stop: stop}
	s.RPC = rpc.NewServer(s.hello)
	d := &Deps{AppDir: appDir, Emit: s.RPC.Broadcast}
	d.Jobs = jobs.NewManager(d.Emit)
	s.Deps = d
	for _, svc := range []any{
		&SettingsService{d: d},
		&WorkspaceService{d: d},
		&StackService{d: d},
		&OverlayService{d: d},
		&JobService{d: d},
		&FilesService{d: d},
		&ServerService{s: s},
	} {
		s.RPC.Register(reflect.TypeOf(svc).Elem().Name(), svc)
	}
	return s
}

func (s *Server) hello() rpc.Hello {
	exe, modTime := executable()
	host, _ := os.Hostname()
	return rpc.Hello{
		Protocol:          rpc.Protocol,
		Version:           Version(),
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

// Version is the build's version: its module version, or its commit.
func Version() string {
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
