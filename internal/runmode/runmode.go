// Package runmode names how much an agent may do without asking. Every handoff
// provider maps the same mode onto its own permissions.
package runmode

import "slices"

const (
	Supervised = "approval-required"
	AutoEdits  = "auto-accept-edits"
	// Auto lets the agent approve routine actions while others still ask. It is
	// the default; full access never is.
	Auto       = "auto"
	FullAccess = "full-access"
	Default    = Auto
)

// Mode is a run mode with the name the app shows for it.
type Mode struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Modes lists every mode, from most to least restrictive.
var Modes = []Mode{
	{Supervised, "Supervised"},
	{AutoEdits, "Auto-accept edits"},
	{Auto, "Auto"},
	{FullAccess, "Full access"},
}

func rank(mode string) int {
	return slices.IndexFunc(Modes, func(m Mode) bool { return m.Value == mode })
}

func Valid(mode string) bool { return rank(mode) >= 0 }

func Label(mode string) string {
	if i := rank(mode); i >= 0 {
		return Modes[i].Label
	}
	return mode
}

// Allowed reports whether a run may use mode under a sign-in approved up to
// ceiling.
func Allowed(mode, ceiling string) bool {
	r, c := rank(mode), rank(ceiling)
	return r >= 0 && c >= 0 && r <= c
}

// UpTo lists the modes a sign-in approved up to ceiling may use. An unknown
// ceiling allows every mode.
func UpTo(ceiling string) []Mode {
	if c := rank(ceiling); c >= 0 {
		return Modes[:c+1]
	}
	return Modes
}

// Clamp returns mode when the ceiling allows it, or else the most permissive
// mode it does allow.
func Clamp(mode, ceiling string) string {
	allowed := UpTo(ceiling)
	if slices.ContainsFunc(allowed, func(m Mode) bool { return m.Value == mode }) {
		return mode
	}
	return allowed[len(allowed)-1].Value
}
