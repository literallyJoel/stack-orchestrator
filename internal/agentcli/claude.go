package agentcli

import (
	"context"
	"encoding/json"

	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
)

var claude = Agent{
	ID:         "claude",
	Name:       "Claude Code",
	Binary:     "claude",
	npmPackage: "@anthropic-ai/claude-code",
	Docs:       "https://docs.claude.com/en/docs/claude-code/setup",

	authArgs:     []string{"auth", "status"},
	signedIn:     claudeSignedIn,
	LoginArgs:    []string{"auth", "login", "--claudeai"},
	TerminalArgs: []string{"auth", "login"},
	logout:       logoutWith("auth", "logout"),
	headless: func(mode, model, prompt string) ([]string, error) {
		perm, err := byMode(mode, map[string]string{
			runmode.Supervised: "plan", runmode.AutoEdits: "acceptEdits", runmode.Auto: "auto", runmode.FullAccess: "bypassPermissions",
		})
		return withModel([]string{"-p", "--permission-mode", perm}, "--model", model, prompt), err
	},
	models:    func(context.Context, string, Agent) []string { return []string{"opus", "sonnet", "haiku"} },
	configEnv: "CLAUDE_CONFIG_DIR",
}

func claudeSignedIn(out []byte) (bool, string) {
	var report struct {
		LoggedIn bool   `json:"loggedIn"`
		Email    string `json:"email"`
		Method   string `json:"authMethod"`
	}
	if json.Unmarshal(out, &report) != nil || !report.LoggedIn {
		return false, ""
	}
	if report.Email != "" {
		return true, report.Email
	}
	return true, report.Method
}
