package agentcli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
)

var openCodeListArgs = []string{"--standalone", "auth", "list", "--format", "json"}

var opencode = Agent{
	ID:            "opencode",
	Name:          "OpenCode",
	Binary:        "opencode",
	Install:       "npm install -g @opencode/cli",
	Docs:          "https://opencode.ai/docs/",
	managedSubdir: "config",
	extraDirs:     map[string]string{"XDG_DATA_HOME": "data"},
	authArgs:      openCodeListArgs,
	signedIn:      openCodeSignedIn,
	LoginArgs:     []string{"--standalone", "auth", "login", "opencode", "--method", "device"},
	TerminalArgs:  []string{"--standalone", "auth", "login"},
	logout:        openCodeLogout,
	headless: func(mode, model, prompt string) ([]string, error) {
		// Without --auto, OpenCode stops at each permission request.
		args, err := byMode(mode, map[string][]string{
			runmode.Supervised: {}, runmode.AutoEdits: {}, runmode.Auto: {"--auto"}, runmode.FullAccess: {"--auto"},
		})
		return withModel(append([]string{"--standalone", "run"}, args...), "-m", model, prompt), err
	},
	models: openCodeModels,
	// OpenCode 2 lists servers under mcp.servers.
	configEnv:  "XDG_CONFIG_HOME",
	userSubdir: ".config",
}

type openCodeCredential struct {
	integration string
	id          string
	account     string
}

func openCodeCredentials(out []byte) ([]openCodeCredential, error) {
	var integrations []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Connections []struct {
			Type  string `json:"type"`
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(out, &integrations); err != nil {
		return nil, err
	}
	var credentials []openCodeCredential
	for _, in := range integrations {
		for _, c := range in.Connections {
			if c.Type != "credential" || c.ID == "" || in.ID == "" {
				continue
			}
			account := in.Name
			if account == "" {
				account = in.ID
			}
			if c.Label != "" && c.Label != account {
				account += " · " + c.Label
			}
			credentials = append(credentials, openCodeCredential{integration: in.ID, id: c.ID, account: account})
		}
	}
	return credentials, nil
}

func openCodeSignedIn(out []byte) (bool, string) {
	credentials, err := openCodeCredentials(out)
	if err != nil || len(credentials) == 0 {
		return false, ""
	}
	return true, credentials[0].account
}

// OpenCode has no single sign-out.
func openCodeLogout(ctx context.Context, run runFunc) error {
	out, err := run(ctx, openCodeListArgs...)
	if err != nil {
		return fmt.Errorf("could not read OpenCode's saved logins")
	}
	credentials, err := openCodeCredentials([]byte(out))
	if err != nil {
		return fmt.Errorf("could not read OpenCode's saved logins")
	}
	for _, c := range credentials {
		if _, err := run(ctx, "--standalone", "auth", "logout", c.integration, c.id); err != nil {
			return err
		}
	}
	return nil
}

func openCodeModels(ctx context.Context, appDir string, a Agent) []string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// The shared background service can use a different account or stall on startup.
	out, err := a.run(ctx, appDir, "--standalone", "models")
	if err != nil {
		return nil
	}
	var models []string
	for _, line := range strings.Split(out, "\n") {
		if l := strings.TrimSpace(line); l != "" && !strings.ContainsAny(l, " \t") {
			models = append(models, l)
		}
	}
	return models
}
