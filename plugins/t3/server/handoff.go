package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/handoffprovider"
	"github.com/literallyJoel/stack-orchestrator/pkg/runmode"
	"github.com/literallyJoel/stack-orchestrator/plugins/t3/internal/t3"
)

func (s *Service) handoffStatus(ctx context.Context) (handoffprovider.Status, error) {
	// The overview still has to check the other agents if T3 is offline.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	connection, err := s.Status(ctx)
	if err != nil {
		return handoffprovider.Status{}, err
	}
	st := handoffprovider.Status{
		Name: "T3 Code", Installed: connection.Installed,
		Ready: connection.Connected && connection.Problem == "", Reason: connection.Problem,
	}
	if !st.Ready && st.Reason == "" {
		st.Reason = "Connect in Settings → T3 Code"
	}
	return st, nil
}

// handoffChoice is what the handoff form chose for a T3 run.
type handoffChoice struct {
	ProjectID          string `json:"projectId"`
	ProviderInstanceID string `json:"providerInstanceId"`
	Model              string `json:"model"`
	// NoProject starts the thread in a scratch folder instead of a project.
	NoProject bool `json:"noProject"`
	// CreateProject adds the repo folder to T3 as a project if none matches
	// it. It waits for the handoff to start, so a form left unsent adds none.
	CreateProject bool `json:"createProject"`
}

// threadPlan is a thread to launch, without its message.
type threadPlan struct {
	BaseURL string           `json:"baseUrl"`
	Launch  t3.LaunchRequest `json:"launch"`
	// RepoPath is where a scratch thread is told to work.
	RepoPath string `json:"repoPath"`
}

// handoffStart works out a thread run for the chosen model and each backup
// model, refusing a handoff T3 cannot take.
func (s *Service) handoffStart(ctx context.Context, req handoffprovider.Request[*handoffChoice]) ([]handoffprovider.Attempt[threadPlan], error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	prefs, creds, err := s.signedIn(ctx)
	if err != nil {
		return nil, err
	}
	client := creds.Client(s.p.Core)
	caps, err := client.Capabilities(ctx)
	if err != nil {
		return nil, err
	}
	if caps.HandoffProblem != "" {
		return nil, errors.New(caps.HandoffProblem)
	}
	mode := req.RuntimeMode
	if !req.ModeChosen {
		mode = runmode.Clamp(mode, caps.Ceiling)
	}
	if !runmode.Allowed(mode, caps.Ceiling) {
		return nil, fmt.Errorf("this sign-in can only run threads in %s. To run in %s, reconnect and approve %s on T3's page",
			runmode.Label(caps.Ceiling), runmode.Label(mode), runmode.Label(mode))
	}
	choice := handoffChoice{}
	if req.Choice != nil {
		choice = *req.Choice
	}
	launch := t3.LaunchRequest{Title: req.Title, RuntimeMode: mode, Scratch: choice.NoProject, ProjectID: choice.ProjectID}
	if launch.ProjectID == "" && !launch.Scratch {
		projects, err := client.Projects(ctx)
		if err != nil {
			return nil, err
		}
		p, ok := t3.ProjectFor(projects, req.RepoPath)
		switch {
		case ok:
			launch.ProjectID = p.ID
		case choice.CreateProject:
			if launch.ProjectID, err = s.AddProject(ctx, req.RepoPath, filepath.Base(req.RepoPath)); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("no T3 project is set up for %s; create one, or start a scratch thread", req.RepoPath)
		}
	}
	primary := t3.ModelRef{ProviderInstanceID: choice.ProviderInstanceID, Model: choice.Model}
	if primary.Empty() {
		primary = t3.ModelRef{ProviderInstanceID: prefs.ProviderInstanceID, Model: prefs.Model}
	}
	var models []t3.ModelRef
	for _, m := range append([]t3.ModelRef{primary}, prefs.BackupModels...) {
		if !m.Empty() && !slices.Contains(models, m) && len(models) <= maxBackups {
			models = append(models, m)
		}
	}
	if len(models) == 0 {
		return nil, errors.New("choose a T3 model")
	}
	out := make([]handoffprovider.Attempt[threadPlan], len(models))
	for i, m := range models {
		l := launch
		l.ProviderInstanceID, l.Model = m.ProviderInstanceID, m.Model
		out[i] = handoffprovider.Attempt[threadPlan]{
			Label: "T3 Code (" + m.Model + ")",
			Data:  threadPlan{BaseURL: prefs.BaseURL, Launch: l, RepoPath: req.RepoPath},
		}
	}
	return out, nil
}

// handoffRun runs one planned thread with the handoff's message, writing its
// progress into the handoff's job.
func (s *Service) handoffRun(ctx context.Context, plan threadPlan, message, job string) handoffprovider.Result {
	_, creds, err := s.signedIn(ctx)
	if err != nil {
		return handoffprovider.Result{Outcome: handoffprovider.Failed, Error: err.Error()}
	}
	if !creds.ForAddress(plan.BaseURL) {
		return handoffprovider.Result{Outcome: handoffprovider.Failed, Error: "the T3 environment changed during this handoff"}
	}
	l := plan.Launch
	l.Prompt = message
	if l.Scratch {
		l.Prompt = scratchNote(plan.RepoPath) + message
	}
	return threadOutcome(creds.Client(s.p.Core).RunThread(ctx, s.p.Core.LogTo(job), l))
}

// threadOutcome says whether a backup may follow a thread run: not when the
// thread may still be running, nor when the user stopped it.
func threadOutcome(th t3.Thread, err error) handoffprovider.Result {
	switch {
	case errors.Is(err, t3.ErrUnconfirmedLaunch):
		return handoffprovider.Result{Outcome: handoffprovider.Unconfirmed, Error: err.Error()}
	case err != nil && th.ID != "":
		return handoffprovider.Result{Outcome: handoffprovider.Unconfirmed, Error: fmt.Sprintf("thread %s may still be running; check it in T3 Code before retrying: %v", th.ID, err)}
	case err != nil:
		return handoffprovider.Result{Outcome: handoffprovider.Failed, Error: err.Error()}
	case th.Completed():
		return handoffprovider.Result{Outcome: handoffprovider.Finished}
	case th.Failed():
		return handoffprovider.Result{Outcome: handoffprovider.Failed, Error: "the run stopped with a failure"}
	default:
		return handoffprovider.Result{Outcome: handoffprovider.Stopped}
	}
}

func scratchNote(repo string) string {
	return fmt.Sprintf("Work in the repository at %s. This thread starts in a scratch folder, so use that absolute path for every file and git command, for example: git -C %s status.\n\n", repo, repo)
}
