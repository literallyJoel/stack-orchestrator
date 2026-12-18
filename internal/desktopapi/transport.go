package desktopapi

import "strings"

// What the app sends and receives when it calls a transport, the desktop part
// that a saved server names (docs/plugins/desktop-api.md, "Transports"). Each
// call is named core.transport.<Call> and takes the saved server's settings
// first.

// Connection is how the app reaches a server: a command it runs on this
// computer and speaks the protocol to over stdin and stdout.
type Connection struct {
	Command []string `json:"command"`
	// Env is added to the app's own environment for the command.
	Env map[string]string `json:"env,omitempty"`
	// Advice explains what the command prints when no server answers.
	Advice []Advice `json:"advice,omitempty"`
}

// Advice is a sentence to add when what a command printed contains Contains.
type Advice struct {
	Contains string `json:"contains"`
	Say      string `json:"say"`
}

// Explain returns msg followed by the first advice that matches it.
func Explain(msg string, advice []Advice) string {
	for _, a := range advice {
		if strings.Contains(msg, a.Contains) {
			return strings.TrimSuffix(msg, ".") + ". " + a.Say
		}
	}
	return msg
}

// RunResult is how a command run on the server's host ended.
type RunResult struct {
	ExitCode int    `json:"exitCode"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}
