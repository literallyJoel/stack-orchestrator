package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/plugins/t3/internal/t3"
)

// timeout bounds each call to the T3 environment, so a stopped T3 cannot hang
// the UI.
const timeout = 30 * time.Second

// maxBackups is how many backup models a handoff falls back to.
const maxBackups = 2

// Service serves the plugin's t3.* methods.
type Service struct {
	p *pluginsdk.Plugin

	mu     sync.Mutex
	signIn *signInAttempt
}

type signInAttempt struct {
	state PendingCode
	gate  chan struct{}
	open  sync.Once
}

// Preferences are the T3 settings the UI edits. They live in the plugin's
// settings, apart from the sign-in, which is a secret.
type Preferences struct {
	BaseURL            string `json:"baseUrl"`
	ProviderInstanceID string `json:"providerInstanceId"`
	Model              string `json:"model"`
	// BackupModels are tried in order when a handoff fails.
	BackupModels []t3.ModelRef `json:"backupModels"`
}

// settings is how Preferences are stored: the model as one object, so the
// generic settings form does not show its ids as text fields.
type settings struct {
	BaseURL      string        `json:"baseUrl"`
	Model        t3.ModelRef   `json:"model"`
	BackupModels []t3.ModelRef `json:"backupModels"`
}

func (s *Service) preferences() (Preferences, error) {
	var v settings
	if err := s.p.Settings(&v); err != nil {
		return Preferences{}, err
	}
	return Preferences{BaseURL: v.BaseURL, ProviderInstanceID: v.Model.ProviderInstanceID, Model: v.Model.Model, BackupModels: v.BackupModels}, nil
}

func (s *Service) signedIn(ctx context.Context) (Preferences, t3.Credentials, error) {
	prefs, err := s.preferences()
	if err != nil {
		return Preferences{}, t3.Credentials{}, err
	}
	creds, err := t3.SignedIn(ctx, s.p.Core, prefs.BaseURL)
	return prefs, creds, err
}

// ConnectionStatus is the T3 connection as the UI shows it.
type ConnectionStatus struct {
	// Installed is true when the t3 command is found or a T3 environment answers.
	// When it is false the UI hides everything T3-specific.
	Installed bool `json:"installed"`
	// CLIFound is true when the t3 command can make sign-in codes.
	CLIFound  bool `json:"cliFound"`
	Connected bool `json:"connected"`
	// HasSignIn is true when a sign-in is stored, even if it has expired or T3 is
	// unreachable. The UI offers Disconnect whenever this is true.
	HasSignIn bool `json:"hasSignIn"`
	Expired   bool `json:"expired"`
	// Ceiling is the most permissive mode a thread may run in, as approved.
	Ceiling      string `json:"ceiling"`
	CeilingLabel string `json:"ceilingLabel"`
	MaxBackups   int    `json:"maxBackups"`
	// Limited is true when this sign-in may not use the recommended mode, Auto.
	Limited bool `json:"limited"`
	// Problem explains an unavailable connection or why a connected account cannot start threads.
	Problem     string      `json:"problem"`
	Preferences Preferences `json:"preferences"`
}

// Status reports the connection and the access it was approved at. It does not
// start a sign-in.
func (s *Service) Status(ctx context.Context) (ConnectionStatus, error) {
	prefs, err := s.preferences()
	if err != nil {
		return ConnectionStatus{}, err
	}
	st := ConnectionStatus{Preferences: prefs, MaxBackups: maxBackups}
	_, st.CLIFound = t3.FindCLI()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	st.Installed = t3.Installed(ctx, prefs.BaseURL)
	creds, err := t3.LoadCredentials(ctx, s.p.Core)
	if err != nil {
		if errors.Is(err, t3.ErrSignInNeeded) {
			return st, nil
		}
		return st, err
	}
	st.HasSignIn = true
	if !creds.ForAddress(prefs.BaseURL) {
		st.Problem = "The saved sign-in belongs to a different T3 address. Connect here or switch back."
		return st, nil
	}
	if creds.Expired(time.Now()) {
		st.Expired = true
		return st, nil
	}
	if !st.Installed {
		return st, nil
	}
	caps, err := creds.Client(s.p.Core).Capabilities(ctx)
	if errors.Is(err, t3.ErrSignInNeeded) {
		st.Problem = "T3 Code no longer accepts this sign-in. Connect again."
		return st, nil
	}
	if err != nil {
		st.Problem = "Could not reach T3 Code: " + err.Error()
		return st, nil
	}
	st.Connected = true
	st.Problem = caps.HandoffProblem
	st.Ceiling = caps.Ceiling
	st.CeilingLabel = runmode.Label(caps.Ceiling)
	st.Limited = caps.Ceiling != "" && !runmode.Allowed(runmode.Default, caps.Ceiling)
	return st, nil
}

// PendingCode is the connection in progress: the sign-in code waiting to be
// used, if any, and the approval page. It is held in memory only while a
// connection is in progress.
type PendingCode struct {
	Code        string `json:"code"`
	ExpiresAt   string `json:"expiresAt"`
	ApprovalURL string `json:"approvalUrl"`
}

func (s *Service) PendingCode() PendingCode {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signIn == nil {
		return PendingCode{}
	}
	return s.signIn.state
}

// OpenApprovalPage lets a sign-in in progress open its approval page. The
// client calls it once the user has copied the code, or chose to go on without.
func (s *Service) OpenApprovalPage() {
	s.mu.Lock()
	attempt := s.signIn
	s.mu.Unlock()
	if attempt != nil {
		attempt.release()
	}
}

func (s *Service) OpenApprovalPageFor(code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if code == "" || s.signIn == nil || s.signIn.state.Code != code {
		return errors.New("the sign-in code changed or expired")
	}
	s.signIn.release()
	return nil
}

func (a *signInAttempt) release() { a.open.Do(func() { close(a.gate) }) }

func (s *Service) change(f func()) {
	s.mu.Lock()
	f()
	var state PendingCode
	if s.signIn != nil {
		state = s.signIn.state
	}
	s.mu.Unlock()
	if err := s.p.Emit("signin", state); err != nil {
		slog.Warn("The sign-in change could not be sent", "err", err)
	}
}

// Connect starts the sign-in as a job. When the t3 command is installed, the job
// makes a one-time code and shows it in the app. The approval page only opens
// once the user has copied the code, or has chosen to open it without copying.
func (s *Service) Connect(ctx context.Context) (pluginsdk.Job, error) {
	prefs, err := s.preferences()
	if err != nil {
		return pluginsdk.Job{}, err
	}
	attempt := &signInAttempt{gate: make(chan struct{})}
	s.mu.Lock()
	if s.signIn != nil {
		s.mu.Unlock()
		return pluginsdk.Job{}, errors.New("a T3 sign-in is already in progress")
	}
	s.signIn = attempt
	s.mu.Unlock()

	clear := func() { s.change(func() { s.signIn = nil }) }
	job, err := s.p.RunJob(ctx, "connect to T3 Code", func(ctx context.Context, log func(string)) error {
		defer clear()
		return s.signInJob(ctx, attempt, prefs.BaseURL, log)
	})
	if err != nil {
		clear()
	}
	return job, err
}

func (s *Service) signInJob(ctx context.Context, attempt *signInAttempt, baseURL string, log func(string)) error {
	waitForCopy := false
	bin, hasCLI := t3.FindCLI()
	if hasCLI {
		code, err := t3.CreateSignInCode(ctx, bin, t3.ClientName)
		if err != nil {
			log("Could not make a sign-in code: " + err.Error())
			log("If the page asks for a code, make one in T3 Settings → Sharing & access.")
		} else {
			waitForCopy = true
			s.change(func() {
				attempt.state.Code = code.Credential
				attempt.state.ExpiresAt = code.ExpiresAt.Format(time.RFC3339)
			})
			defer func() {
				// Revoke it if the page did not use it, so it cannot be spent later.
				_ = t3.RevokeSignInCode(context.Background(), bin, code.ID)
			}()
			log("Copy the sign-in code shown in the app. The approval page opens after you copy it.")
		}
	} else {
		log("The t3 command was not found. If the page asks for a code, make one in T3 Settings → Sharing & access.")
	}

	open := func(u string) error {
		s.change(func() { attempt.state.ApprovalURL = u })
		if waitForCopy {
			select {
			case <-attempt.gate:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return s.p.Core.OpenURL(ctx, u)
	}
	creds, err := t3.Login(ctx, baseURL, t3.LoginOptions{Open: open, Log: log})
	if err != nil {
		return err
	}
	if err := t3.SaveCredentials(ctx, s.p.Core, creds); err != nil {
		return err
	}
	capsCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	caps, err := creds.Client(s.p.Core).Capabilities(capsCtx)
	switch {
	case err != nil:
		log("Connected.")
	case caps.HandoffProblem != "":
		log("Connected. " + caps.HandoffProblem + ".")
	default:
		log("Connected. This sign-in can run threads up to " + runmode.Label(caps.Ceiling) + ".")
	}
	return nil
}

// OpenThread opens a thread, such as the one an overlay's t3.thread annotation
// holds, in T3 Code's web app.
func (s *Service) OpenThread(ctx context.Context, thread t3.ThreadRef) error {
	prefs, err := s.preferences()
	if err != nil {
		return err
	}
	return s.p.Core.OpenURL(ctx, t3.ThreadURL(prefs.BaseURL, thread))
}

// Disconnect forgets the sign-in. Access is revoked on T3's side from its
// Settings → Sharing & access.
func (s *Service) Disconnect(ctx context.Context) error {
	return t3.DeleteCredentials(ctx, s.p.Core)
}

// SetPreferences saves the T3 settings. The base URL must be a loopback or https
// address, because the sign-in cannot finish over plain http elsewhere.
func (s *Service) SetPreferences(ctx context.Context, p Preferences) error {
	u, err := url.Parse(p.BaseURL)
	if err != nil || u.Host == "" {
		return errors.New("the T3 address must be a full URL, such as http://127.0.0.1:3773")
	}
	if len(p.BackupModels) > maxBackups {
		return fmt.Errorf("choose at most %d backup models", maxBackups)
	}
	for _, b := range p.BackupModels {
		if b.Empty() {
			return errors.New("a backup model needs both a provider and a model")
		}
	}
	localHTTP := u.Scheme == "http" && isLoopback(u.Hostname())
	if u.Scheme != "https" && !localHTTP {
		return errors.New("the T3 address must be https, or http on this machine")
	}
	backups := p.BackupModels
	if backups == nil {
		backups = []t3.ModelRef{}
	}
	return s.p.Core.SetSettings(ctx, map[string]any{
		"baseUrl":      p.BaseURL,
		"model":        t3.ModelRef{ProviderInstanceID: p.ProviderInstanceID, Model: p.Model},
		"backupModels": backups,
	})
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// HandoffOptions are what the handoff form can choose from for a repo. They
// are also T3's answer to the handoff provider point's Options call.
type HandoffOptions struct {
	Problem  string         `json:"problem,omitempty"`
	Projects []t3.Project   `json:"projects"`
	Project  *t3.Project    `json:"project"`
	Models   []t3.Model     `json:"models"`
	Modes    []runmode.Mode `json:"modes"`
	// Choice starts with the saved model.
	Choice handoffChoice `json:"choice"`
}

// Options loads the projects, models and run modes for a handoff of the repo
// at repoPath.
func (s *Service) Options(ctx context.Context, repoPath string) (HandoffOptions, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	prefs, creds, err := s.signedIn(ctx)
	if err != nil {
		return HandoffOptions{}, err
	}
	client := creds.Client(s.p.Core)
	projects, err := client.Projects(ctx)
	if err != nil {
		return HandoffOptions{}, err
	}
	caps, err := client.Capabilities(ctx)
	if err != nil {
		return HandoffOptions{}, err
	}
	saved := handoffChoice{ProviderInstanceID: prefs.ProviderInstanceID, Model: prefs.Model}
	opts := HandoffOptions{Projects: projects, Models: caps.Models, Choice: saved, Problem: caps.HandoffProblem}
	if opts.Problem == "" {
		opts.Modes = runmode.UpTo(caps.Ceiling)
	}
	if p, ok := t3.ProjectFor(projects, repoPath); ok {
		opts.Project = &p
	}
	return opts, nil
}

// AddProject registers a repo folder with T3 as a project, so it can be handed
// off to. It returns the new project's id.
func (s *Service) AddProject(ctx context.Context, repoPath, title string) (string, error) {
	bin, ok := t3.FindCLI()
	if !ok {
		return "", errors.New("the t3 command is not installed, so the project cannot be added from here")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return t3.AddProject(ctx, bin, repoPath, title)
}
