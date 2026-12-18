// Package logging defines the portable records shared by server plugins.
// The core discovers sources on demand. A source needs no particular viewer.
package logging

import (
	"regexp"
	"slices"
	"time"
)

const (
	Point         = "core.logSource"
	EntriesMethod = Point + ".Entries"

	// Limits apply to each source independently.
	MaxWindow  = 7 * 24 * time.Hour
	MaxEntries = 100
)

// Scope identifies a saved stack and the Compose project to query.
type Scope struct {
	Stack   string `json:"stack"`
	Project string `json:"project"`
}

// Request never carries search text, credentials or another source's records.
type Request struct {
	Stack string    `json:"stack"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Limit int       `json:"limit"`
	// Readers looking up events can skip ordinary lines before applying Limit.
	MarkersOnly bool `json:"markersOnly,omitempty"`
}

// Contains uses the same inclusive time bounds for producers and readers.
func (q Request) Contains(at time.Time) bool {
	return !at.Before(q.Start) && !at.After(q.End)
}

// Entry is a searchable line. Markers provide context even when the viewer
// filters messages. The core fills in Source using the plugin's identity.
type Entry struct {
	Time      time.Time         `json:"time"`
	Service   string            `json:"service,omitempty"`
	Container string            `json:"container,omitempty"`
	Level     string            `json:"level"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields,omitempty"`
	// Marker names an event type such as "Build" or "Deployment". Leave it
	// empty for ordinary lines. Use Message for the individual event.
	Marker string `json:"marker,omitempty"`
	Source string `json:"source,omitempty"`
}

type Batch struct {
	Entries     []Entry  `json:"entries"`
	Unavailable []string `json:"unavailable,omitempty"`
	Truncated   bool     `json:"truncated,omitempty"`
}

var serviceName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$")
var levels = []string{"trace", "debug", "info", "warn", "error", "fatal"}

func ValidService(name string) bool { return serviceName.MatchString(name) }
func ValidLevel(level string) bool  { return slices.Contains(levels, level) }

// Valid bounds one record before it is returned to readers.
func (e Entry) Valid() bool {
	if e.Message == "" || len(e.Marker) > 80 || len(e.Fields) > 64 || len(e.Container) > 128 || (e.Service != "" && !ValidService(e.Service)) ||
		(e.Level != "" && !ValidLevel(e.Level)) {
		return false
	}
	size := len(e.Message) + len(e.Marker)
	for k, v := range e.Fields {
		size += len(k) + len(v)
	}
	return size <= 16<<10
}
