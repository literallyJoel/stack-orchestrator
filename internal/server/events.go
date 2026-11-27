package server

import (
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// Events the server sends to its clients, besides those named in the jobs
// package.
const (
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
	jobs.UpdateEvent:   jobs.Info{},
	jobs.OutputEvent:   jobs.Output{},
	ConfigChangedEvent: false,
	OpenURLEvent:       "",
	JobDoneEvent:       JobDone{},
}

// JobDone is a finished job the user asked to hear about, and the title its
// notification has when it succeeded.
type JobDone struct {
	Job   jobs.Info `json:"job"`
	Title string    `json:"title"`
}
