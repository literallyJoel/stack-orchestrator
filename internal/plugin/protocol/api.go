// Package protocol defines the wire types shared by the core, desktop app and Go plugin SDK.
package protocol

import (
	"fmt"
	"net/url"
	"time"
)

const (
	// Settings include secrets. Send this event only to the owning plugin.
	SettingsChangedEvent = "settings.changed"
	ForwardEvent         = "forward.event"
	CancelJobEvent       = "jobs.cancel"
	WarningEvent         = "$/warning"
)

type JobRef struct {
	ID string `json:"id"`
}

type ItemRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Job is a job in the app's jobs panel.
type Job struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Status is "running", "succeeded", "failed" or "cancelled".
	Status    string    `json:"status"`
	StartedAt time.Time `json:"startedAt"`
	// EndedAt is the zero time while the job runs.
	EndedAt time.Time `json:"endedAt"`
	Error   string    `json:"error,omitempty"`
}

// CheckPage restricts page requests to HTTP and HTTPS. Desktop deep links have a separate API.
func CheckPage(page string) error {
	if u, err := url.Parse(page); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("only http and https pages can be opened, not %q", page)
	}
	return nil
}
