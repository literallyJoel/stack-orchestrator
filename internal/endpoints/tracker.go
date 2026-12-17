package endpoints

import (
	"sync"
	"time"
)

const (
	// KeepChecks is how many probes of each endpoint are kept: a day at one
	// every 30 seconds.
	KeepChecks = 2880
	// RecentChecks is how many of the latest checks a Status lists.
	RecentChecks = 30
)

// Check is one probe, as kept.
type check struct {
	at      int64 // Unix seconds
	up      bool
	latency uint32 // milliseconds
	status  uint16
}

type track struct {
	endpoint Endpoint
	checks   []check
	// since is when the endpoint last changed between up and down.
	since       time.Time
	failures    int
	last        Result
	lastChecked bool
}

// Tracker keeps probe history for one stack. Its zero value is ready to use.
type Tracker struct {
	mu     sync.Mutex
	order  []string
	tracks map[string]*track
}

// Set refreshes the tracked endpoints, forgetting any no longer listed.
func (t *Tracker) Set(endpoints []Endpoint) {
	t.mu.Lock()
	defer t.mu.Unlock()
	next := map[string]*track{}
	t.order = t.order[:0]
	for _, e := range endpoints {
		tr := t.tracks[e.ID]
		if tr == nil {
			tr = &track{}
		}
		tr.endpoint = e
		next[e.ID] = tr
		t.order = append(t.order, e.ID)
	}
	t.tracks = next
}

// Endpoints returns the endpoints tracked, which are what to probe.
func (t *Tracker) Endpoints() []Endpoint {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Endpoint, 0, len(t.order))
	for _, id := range t.order {
		out = append(out, t.tracks[id].endpoint)
	}
	return out
}

// Record adds a probe's result for the endpoint, if it is still tracked.
func (t *Tracker) Record(id string, r Result) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tr := t.tracks[id]
	if tr == nil {
		return
	}
	up := r.Up(tr.endpoint.ExpectedStatus)
	if !tr.lastChecked || up != tr.checks[len(tr.checks)-1].up {
		tr.since = r.At
	}
	if up {
		tr.failures = 0
	} else {
		tr.failures++
	}
	tr.lastChecked = true
	tr.last = r
	// #nosec G115 -- the latency is capped at 2^31 ms and HTTP status codes fit in 16 bits.
	tr.checks = append(tr.checks, check{at: r.At.Unix(), up: up, latency: uint32(min(r.Latency.Milliseconds(), 1<<31)), status: uint16(r.StatusCode)})
	if over := len(tr.checks) - KeepChecks; over > 0 {
		tr.checks = append(tr.checks[:0], tr.checks[over:]...)
	}
}

// Status is how an endpoint is doing.
type Status struct {
	Endpoint
	// Checked is whether it has been probed yet; the fields below are zero until it has.
	Checked bool `json:"checked"`
	Up      bool `json:"up"`
	// StatusCode is the HTTP status of the latest probe, or 0 when it got no answer.
	StatusCode int `json:"statusCode"`
	LatencyMs  int `json:"latencyMs"`
	// Error is a short reason the latest probe got no answer, such as "timed
	// out" or "connection refused".
	Error     string     `json:"error,omitempty"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	// Since is when it last went up or down.
	Since *time.Time `json:"since,omitempty"`
	// ConsecutiveFailures counts the latest probes in a row that were down.
	ConsecutiveFailures int `json:"consecutiveFailures"`
	// UptimePercent is the share of the kept probes that were up, or null before the first.
	UptimePercent *float64 `json:"uptimePercent"`
	// Checks is how many probes UptimePercent is of.
	Checks int `json:"checks"`
	// CertExpiresAt is when an https endpoint's certificate expires.
	CertExpiresAt *time.Time `json:"certExpiresAt,omitempty"`
	// Recent are the latest probes, oldest first.
	Recent []Recent `json:"recent"`
}

// Recent is one probe, for a graph of the latest.
type Recent struct {
	Time      int64 `json:"time"`
	Up        bool  `json:"up"`
	LatencyMs int   `json:"latencyMs"`
}

// Statuses returns how each tracked endpoint is doing.
func (t *Tracker) Statuses() []Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Status, 0, len(t.order))
	for _, id := range t.order {
		tr := t.tracks[id]
		s := Status{Endpoint: tr.endpoint, Checks: len(tr.checks), Recent: []Recent{}}
		// Statuses go to the dashboard's viewers, who need not see a token in a query.
		s.URL = Redact(s.URL)
		if tr.lastChecked {
			at, since := tr.last.At, tr.since
			s.Checked, s.Up = true, tr.checks[len(tr.checks)-1].up
			s.StatusCode, s.LatencyMs, s.Error = tr.last.StatusCode, int(tr.last.Latency.Milliseconds()), tr.last.Err
			s.CheckedAt, s.Since, s.ConsecutiveFailures = &at, &since, tr.failures
			s.CertExpiresAt = tr.last.CertNotAfter
			ups := 0
			for _, c := range tr.checks {
				if c.up {
					ups++
				}
			}
			pct := float64(ups) / float64(len(tr.checks)) * 100
			s.UptimePercent = &pct
			from := max(0, len(tr.checks)-RecentChecks)
			for _, c := range tr.checks[from:] {
				s.Recent = append(s.Recent, Recent{Time: c.at, Up: c.up, LatencyMs: int(c.latency)})
			}
		}
		out = append(out, s)
	}
	return out
}
