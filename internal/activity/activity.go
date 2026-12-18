// Package activity keeps a bounded log of what happened lately, for the
// dashboard's timeline: jobs, deploys, container restarts and overlay
// switches. An item holds only a short message of the server's own wording and
// the IDs and branches it concerns, never job output, commands or environment.
package activity

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Event carries each new Item to the clients.
const Event = "activity.item"

// Capacity is how many items the log keeps; older ones are dropped.
const Capacity = 500

const (
	// DefaultLimit and MaxLimit bound the items Recent returns.
	DefaultLimit = 50
	MaxLimit     = 200
	// maxText bounds the text fields of an item.
	maxText = 200
)

// Severities of an item.
const (
	Info    = "info"
	Success = "success"
	Warning = "warning"
	Error   = "error"
)

// Kinds of item.
const (
	JobStarted       = "job.started"
	JobFinished      = "job.finished"
	DeployStarted    = "deploy.started"
	DeployFinished   = "deploy.finished"
	RollbackStarted  = "rollback.started"
	RollbackFinished = "rollback.finished"

	ContainerRestarted = "container.restarted"
	ContainerOOM       = "container.oom"
	ContainerExited    = "container.exited"
	ContainerUnhealthy = "container.unhealthy"
	ContainerHealthy   = "container.healthy"

	OverlaySwitched    = "overlay.switched"
	TemporaryStarted   = "overlay.temporary.started"
	TemporaryEnded     = "overlay.temporary.ended"
	StackSwitched      = "stack.switched"
	DockerUnreachable  = "docker.unreachable"
	DockerReachedAgain = "docker.reachable"
)

// Item is one thing that happened.
type Item struct {
	// ID rises with each item, from 1 for each run of the server.
	ID   uint64    `json:"id"`
	Time time.Time `json:"time"`
	Kind string    `json:"kind"`
	// Severity is info, success, warning or error.
	Severity string `json:"severity"`
	// Message is one line, such as "web restarted" or "Job up Dev failed".
	Message string `json:"message"`
	// Stack, Service, Overlay and Job say what it concerns, when they do.
	Stack    string            `json:"stack,omitempty"`
	Service  string            `json:"service,omitempty"`
	Overlay  string            `json:"overlay,omitempty"`
	Branches map[string]string `json:"branches,omitempty"`
	Job      string            `json:"job,omitempty"`
	// Status is a finished job's: succeeded, failed or cancelled.
	Status string `json:"status,omitempty"`
	// Count and Since are set on an item that stands for several of one thing,
	// as a container restarting again and again: how many, and when the first
	// was. Time is then when the latest was. Update changes such an item.
	Count int       `json:"count,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

// Log is the bounded log.
type Log struct {
	mu    sync.Mutex
	items []Item // oldest first
	seq   uint64
	now   func() time.Time
	// OnAdd is called with each item added, outside the log's lock.
	OnAdd func(Item)
}

func New() *Log { return &Log{now: time.Now} }

// Add records an item, setting its ID and, when it has none, its time.
func (l *Log) Add(it Item) Item {
	it.Message = clip(it.Message)
	it.Stack, it.Service, it.Overlay, it.Job = clip(it.Stack), clip(it.Service), clip(it.Overlay), clip(it.Job)
	if it.Severity == "" {
		it.Severity = Info
	}
	l.mu.Lock()
	l.seq++
	it.ID = l.seq
	if it.Time.IsZero() {
		it.Time = l.now()
	}
	l.items = append(l.items, it)
	if over := len(l.items) - Capacity; over > 0 {
		l.items = append(l.items[:0], l.items[over:]...)
	}
	onAdd := l.OnAdd
	l.mu.Unlock()
	if onAdd != nil {
		onAdd(it)
	}
	return it
}

// Update changes the item with the ID in place, keeping its ID and place in the
// log, and sends it to the clients as an item added is, so a client that holds
// it by ID replaces it. change gets the item as it is. It reports false, and
// does nothing, when the item is not in the log: it was never there, or has been
// dropped for newer ones.
func (l *Log) Update(id uint64, change func(*Item)) (Item, bool) {
	l.mu.Lock()
	// Items are in ID order, and the one wanted is usually near the end.
	i := len(l.items) - 1
	for i >= 0 && l.items[i].ID > id {
		i--
	}
	if i < 0 || l.items[i].ID != id {
		l.mu.Unlock()
		return Item{}, false
	}
	it := l.items[i]
	change(&it)
	it.ID = id
	it.Message = clip(it.Message)
	if it.Severity == "" {
		it.Severity = Info
	}
	l.items[i] = it
	onAdd := l.OnAdd
	l.mu.Unlock()
	if onAdd != nil {
		onAdd(it)
	}
	return it, true
}

// Recent returns the newest items, newest first. A limit of 0 or less means
// DefaultLimit, and more than MaxLimit is MaxLimit.
func (l *Log) Recent(limit int) []Item {
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	l.mu.Lock()
	defer l.mu.Unlock()
	n := min(limit, len(l.items))
	out := make([]Item, 0, n)
	for i := len(l.items) - 1; i >= len(l.items)-n; i-- {
		out = append(out, l.items[i])
	}
	return out
}

// Len is how many items the log holds.
func (l *Log) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.items)
}

// clip makes text one line of at most maxText characters.
func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= maxText {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxText-1]) + "…"
}
