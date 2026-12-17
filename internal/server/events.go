package server

import (
	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
)

// Events the server sends to its clients, besides those named in the jobs and
// approvals packages.
const (
	AuditEvent         = "mcp:audit"
	NotifyEvent        = "mcp:notify"
	ReviewEvent        = "mcp:review"
	ConfigChangedEvent = "config:changed"
	// OpenURLEvent asks the client to open a page in the user's browser, since
	// the server may run on another machine.
	OpenURLEvent = "client:open-url"
	// JobDoneEvent asks the client to show a desktop notification for a job
	// that finished.
	JobDoneEvent = "client:job-done"
)

// EventData holds a value of each event's data type, so a client can decode
// events into the types the server sent.
var EventData = map[string]any{
	jobs.UpdateEvent:                jobs.Info{},
	jobs.OutputEvent:                jobs.Output{},
	host.StateEvent:                 host.Status{},
	approvals.RequestedEvent:        approvals.Request{},
	approvals.ClosedEvent:           approvals.Closed{},
	AuditEvent:                      approvals.AuditEntry{},
	NotifyEvent:                     Notice{},
	ReviewEvent:                     ReviewRequest{},
	ConfigChangedEvent:              false,
	OpenURLEvent:                    "",
	JobDoneEvent:                    JobDone{},
	coreapi.AnnotationsChangedEvent: coreapi.AnnotationChange{},
	stats.SampleEvent:               stats.Snapshot{},
	activity.Event:                  activity.Item{},
	UpdateEvent:                     UpdateInfo{},
}

// Notice is a message an agent shows the user.
type Notice struct {
	Message string `json:"message"`
	Tone    Tone   `json:"tone"`
}

type Tone string

const (
	ToneInfo    Tone = "info"
	ToneSuccess Tone = "success"
	ToneError   Tone = "error"
)

// ReviewRequest is an agent saying an overlay is ready for review.
type ReviewRequest struct {
	Overlay string `json:"overlay"`
	Summary string `json:"summary"`
}

// JobDone is a finished job the user asked to hear about, and the title its
// notification has when it succeeded.
type JobDone struct {
	Job   jobs.Info `json:"job"`
	Title string    `json:"title"`
}
