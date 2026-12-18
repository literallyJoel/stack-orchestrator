// Package handoffprovider defines the wire contract shared by the handoff
// plugin and its providers. See plugins/handoff/docs/handoff-provider.md.
package handoffprovider

const (
	Point         = "handoff.provider"
	StatusMethod  = Point + ".Status"
	OptionsMethod = Point + ".Options"
	StartMethod   = Point + ".Start"
	RunMethod     = Point + ".Run"
)

type Status struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Ready     bool   `json:"ready"`
	Reason    string `json:"reason"`
}

// Request carries the provider's own choice. The handoff plugin preserves
// this as raw JSON. A backup gets null so its saved choice applies.
type Request[C any] struct {
	Title       string `json:"title"`
	RepoPath    string `json:"repoPath"`
	RuntimeMode string `json:"runtimeMode"`
	// A provider can lower a saved mode, but must honor an explicit choice.
	ModeChosen bool `json:"modeChosen"`
	Choice     C    `json:"choice"`
}

// Attempt.Data is opaque to the handoff plugin and returned to Run unchanged.
type Attempt[D any] struct {
	Label string `json:"label"`
	Data  D      `json:"data"`
}

const (
	Finished    = "finished"
	Failed      = "failed"
	Stopped     = "stopped"
	Unconfirmed = "unconfirmed"
)

// Only a confirmed failure permits another attempt on the same checkout.
type Result struct {
	Outcome string `json:"outcome"`
	Error   string `json:"error,omitempty"`
}
