// Package desktopapi exposes the wire types for desktop transport plugins.
// Prompt handling and the host's keychain stay on the desktop.
package desktopapi

import (
	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/editor"
)

type Connection = desktopapi.Connection
type RunResult = desktopapi.RunResult
type Advice = desktopapi.Advice
type ServerBuild = desktopapi.ServerBuild
type Prompt = desktopapi.Prompt

const (
	Text    = desktopapi.Text
	Secret  = desktopapi.Secret
	Confirm = desktopapi.Confirm
	HostKey = desktopapi.HostKey
	VSCode  = editor.VSCode
	Zed     = editor.Zed
)

// Explain adds the transport's advice for the first matching error.
func Explain(message string, advice []Advice) string {
	return desktopapi.Explain(message, advice)
}
