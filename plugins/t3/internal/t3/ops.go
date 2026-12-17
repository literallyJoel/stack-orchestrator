package t3

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
)

type Project struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	WorkspaceRoot string `json:"workspaceRoot"`
}

type Model struct {
	ProviderInstanceID string `json:"providerInstanceId"`
	ProviderName       string `json:"providerName"`
	Model              string `json:"model"`
	Label              string `json:"label"`
}

type ModelRef struct {
	ProviderInstanceID string `json:"providerInstanceId"`
	Model              string `json:"model"`
}

func (m ModelRef) Empty() bool { return m.ProviderInstanceID == "" || m.Model == "" }

type LaunchRequest struct {
	ProjectID          string
	Title              string
	Prompt             string
	ProviderInstanceID string
	Model              string
	RuntimeMode        string
	// Scratch starts the thread in a scratch folder rather than a project.
	Scratch bool
	// ClientRequestID makes a retried launch return the same thread.
	ClientRequestID string
}

type Thread struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	// Reply is the agent's latest message, once it has one.
	Reply              string `json:"reply"`
	WaitingForApproval bool   `json:"waitingForApproval"`
}

func (t Thread) Completed() bool { return t.Status == "completed" }

func (t Thread) Failed() bool { return t.Status == "failed" }

func (t Thread) Done() bool {
	return t.Completed() || t.Failed() || t.Status == "interrupted" || t.Status == "cancelled"
}

// refresh keeps the session while its stored sign-in is current. Re-checking
// the secret lets disconnects, expiry and a new sign-in affect running jobs.
func (c *Client) refresh(ctx context.Context) error {
	creds, err := SignedIn(ctx, c.secrets, c.baseURL)
	if err != nil {
		return err
	}
	if c.token != creds.Token.AccessToken {
		*c = *creds.Client(c.secrets)
	}
	return nil
}

// Projects lists the projects that are not archived or deleted.
func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	var res struct {
		Projects []struct {
			ID            string  `json:"id"`
			Title         string  `json:"title"`
			WorkspaceRoot string  `json:"workspaceRoot"`
			ArchivedAt    *string `json:"archivedAt"`
			DeletedAt     *string `json:"deletedAt"`
		} `json:"projects"`
	}
	if err := c.callTool(ctx, "t3_project_list", map[string]any{"limit": 200}, &res); err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(res.Projects))
	for _, p := range res.Projects {
		if p.ArchivedAt != nil || p.DeletedAt != nil {
			continue
		}
		out = append(out, Project{ID: p.ID, Title: p.Title, WorkspaceRoot: p.WorkspaceRoot})
	}
	return out, nil
}

// ProjectFor returns the project whose folder is path, or else the deepest one
// that holds it.
func ProjectFor(projects []Project, path string) (Project, bool) {
	best, found := Project{}, false
	for _, p := range projects {
		if fspath.Within(path, p.WorkspaceRoot) && (!found || len(p.WorkspaceRoot) > len(best.WorkspaceRoot)) {
			best, found = p, true
		}
	}
	return best, found
}

// Capabilities is what this sign-in can see and do: the most permissive runtime
// mode a thread may run in, and the enabled provider models.
type Capabilities struct {
	// Ceiling is the runtime mode the sign-in was approved at. A handoff cannot
	// run in a broader mode.
	Ceiling        string  `json:"ceiling"`
	Models         []Model `json:"models"`
	HandoffProblem string  `json:"handoffProblem,omitempty"`
}

const readOnlyMessage = "Read-only access. Reconnect and choose Supervised or higher to start threads"

func (c *Client) Capabilities(ctx context.Context) (Capabilities, error) {
	var res struct {
		RuntimeMode string `json:"runtimeMode"`
		Providers   []struct {
			ProviderInstanceID string   `json:"providerInstanceId"`
			DisplayName        string   `json:"displayName"`
			Constraints        []string `json:"constraints"`
			Models             []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := c.callTool(ctx, "orchestrator_capabilities", map[string]any{}, &res); err != nil {
		return Capabilities{}, err
	}
	// T3 reports a Supervised runtime even when the sign-in only grants reads.
	if c.readOnly {
		return Capabilities{HandoffProblem: readOnlyMessage}, nil
	}
	if !runmode.Valid(res.RuntimeMode) {
		return Capabilities{HandoffProblem: "T3 Code did not report a supported run mode. Reconnect to start threads"}, nil
	}
	var out []Model
	for _, p := range res.Providers {
		if len(p.Constraints) > 0 {
			continue
		}
		for _, m := range p.Models {
			label := m.Label
			if label == "" {
				label = m.ID
			}
			out = append(out, Model{
				ProviderInstanceID: p.ProviderInstanceID,
				ProviderName:       p.DisplayName,
				Model:              m.ID,
				Label:              label,
			})
		}
	}
	caps := Capabilities{Ceiling: res.RuntimeMode, Models: out}
	if len(out) == 0 {
		caps.HandoffProblem = "No models available. Enable a model in T3 Code to start threads"
	}
	return caps, nil
}

// ErrUnconfirmedLaunch means T3 may already have accepted the launch.
var ErrUnconfirmedLaunch = errors.New("T3 thread launch could not be confirmed")

func (c *Client) launch(ctx context.Context, req LaunchRequest) (string, error) {
	if c.readOnly {
		return "", errors.New(readOnlyMessage)
	}
	if req.ProjectID == "" && !req.Scratch {
		return "", errors.New("choose a T3 project, or start a scratch thread")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return "", errors.New("the handoff needs a prompt")
	}
	if req.ProviderInstanceID == "" || req.Model == "" {
		return "", errors.New("choose a T3 model")
	}
	mode := req.RuntimeMode
	if mode == "" {
		mode = runmode.Default
	}
	if !runmode.Valid(mode) {
		return "", fmt.Errorf("unknown runtime mode %q", mode)
	}
	args := map[string]any{
		"title":   req.Title,
		"message": req.Prompt,
		"modelSelection": map[string]any{
			"instanceId": req.ProviderInstanceID,
			"model":      req.Model,
		},
		"runtimeMode":     mode,
		"interactionMode": "default",
	}
	if req.Scratch {
		args["scratch"] = true
	} else {
		args["projectId"] = req.ProjectID
		args["workspaceStrategy"] = map[string]any{"type": "root"}
	}
	if req.ClientRequestID == "" {
		req.ClientRequestID = "handoff-" + rand.Text()
	}
	args["clientRequestId"] = req.ClientRequestID
	var res struct {
		ThreadID string `json:"threadId"`
	}
	err := c.callTool(ctx, "t3_thread_launch", args, &res)
	if err == nil {
		if id := strings.TrimSpace(res.ThreadID); id != "" {
			return id, nil
		}
		err = errors.New("T3 Code returned no thread ID")
	}
	var refused refusedCall
	if errors.As(err, &refused) {
		return "", err
	}
	return "", fmt.Errorf("%w for client request %s. Check T3 Code before retrying: %w", ErrUnconfirmedLaunch, req.ClientRequestID, err)
}

func (c *Client) readThread(ctx context.Context, threadID string) (Thread, error) {
	var res struct {
		Thread struct {
			ThreadID            string `json:"threadId"`
			Status              string `json:"status"`
			PendingRequestCount int    `json:"pendingRequestCount"`
		} `json:"thread"`
		Items []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"items"`
	}
	if err := c.callTool(ctx, "t3_thread_read", map[string]any{"threadId": threadID, "view": "activity"}, &res); err != nil {
		return Thread{}, err
	}
	t := Thread{
		ID:                 res.Thread.ThreadID,
		Status:             res.Thread.Status,
		WaitingForApproval: res.Thread.PendingRequestCount > 0,
	}
	if t.ID == "" {
		t.ID = threadID
	}
	for _, item := range res.Items {
		if item.Type == "assistant_message" {
			t.Reply = item.Text
		}
	}
	return t, nil
}

// RunThread launches a thread and waits for its run to finish. It logs when
// the thread waits for an answer in T3, and the agent's reply once it
// completes. If observation fails after launch, the returned thread retains
// its ID: the remote run may still be operating on the checkout.
func (c *Client) RunThread(ctx context.Context, log func(string), req LaunchRequest) (Thread, error) {
	if err := c.refresh(ctx); err != nil {
		return Thread{}, err
	}
	id, err := c.launch(ctx, req)
	if err != nil {
		return Thread{}, err
	}
	log(fmt.Sprintf("Started on %s, thread %s.", req.Model, id))
	return waitForThread(ctx, id, log, func() (Thread, error) {
		if err := c.refresh(ctx); err != nil {
			return Thread{}, err
		}
		th, err := c.readThread(ctx, id)
		if err != nil {
			c.session, c.ready = "", false
		}
		return th, err
	})
}

func waitForThread(ctx context.Context, id string, log func(string), read func() (Thread, error)) (Thread, error) {
	const maxReadErrors = 6
	readErrors := 0
	waitingLogged := false
	for {
		th, err := read()
		switch {
		case ctx.Err() != nil:
			return Thread{ID: id}, ctx.Err()
		case err != nil:
			readErrors++
			if readErrors >= maxReadErrors {
				return Thread{ID: id}, fmt.Errorf("lost track of thread %s: %w", id, err)
			}
		case th.Done():
			if th.Completed() && th.Reply != "" {
				log("Reply from the agent:")
				log(th.Reply)
			}
			return th, nil
		default:
			readErrors = 0
			if th.WaitingForApproval && !waitingLogged {
				log("Waiting for an answer in T3 Code.")
				waitingLogged = true
			}
		}
		select {
		case <-ctx.Done():
			return Thread{ID: id}, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}
