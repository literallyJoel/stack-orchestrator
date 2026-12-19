package agentcli

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
)

var codex = Agent{
	ID:         "codex",
	Name:       "Codex",
	Binary:     "codex",
	npmPackage: "@openai/codex",
	Docs:       "https://github.com/openai/codex",

	authArgs:     []string{"login", "status"},
	signedIn:     codexSignedIn,
	LoginArgs:    []string{"login", "--device-auth"},
	TerminalArgs: []string{"login"},
	logout:       logoutWith("logout"),
	headless: func(mode, model, prompt string) ([]string, error) {
		sandbox, err := byMode(mode, map[string]string{
			runmode.Supervised: "read-only", runmode.AutoEdits: "workspace-write", runmode.Auto: "workspace-write", runmode.FullAccess: "danger-full-access",
		})
		return withModel([]string{"exec", "--sandbox", sandbox}, "-m", model, prompt), err
	},
	models:     codexModels,
	configEnv:  "CODEX_HOME",
	userSubdir: ".codex",
}

// Codex writes warnings and status to stderr. Keep even masked API keys
// out of the account label, including on older CLIs.
func codexSignedIn(out []byte) (bool, string) {
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSpace(line)
		if line == "API key configured" || strings.HasPrefix(line, "API key configured - ") {
			return true, "API key"
		}
		if method, ok := strings.CutPrefix(line, "Logged in using "); ok {
			if strings.Contains(strings.ToLower(method), "api key") {
				return true, "API key"
			}
			return true, method
		}
		if line == "Logged in" {
			return true, ""
		}
	}
	return false, ""
}

func codexModels(_ context.Context, appDir string, a Agent) []string {
	root, err := os.OpenRoot(Home(appDir, a.ID))
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile("models_cache.json")
	if err != nil {
		return nil
	}
	var cache struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &cache) != nil {
		return nil
	}
	var out []string
	for _, m := range cache.Models {
		if m.Slug != "" && m.Visibility != "hide" {
			out = append(out, m.Slug)
		}
	}
	return out
}
