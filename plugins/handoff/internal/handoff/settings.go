// Package handoff hands repo work to an agent: a command-line agent, through
// the agents plugin, or a plugin that contributes the handoff provider point.
// A handoff tries the chosen provider and model first, then the saved backups,
// moving on only when a run fails.
package handoff

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/handoffprovider"
	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

// MaxBackups is how many backups a handoff falls back to: providers, and the
// models of each provider.
const MaxBackups = 2

// Settings are where handoffs go and how they run. The default is used by the
// buttons; the backups are tried in order when a provider's run fails. A
// provider plugin keeps its own models.
type Settings struct {
	// DefaultProvider is the provider the buttons use. Empty uses the first
	// provider that is ready, so handoffs work with whatever is set up.
	DefaultProvider string   `json:"defaultProvider"`
	BackupProviders []string `json:"backupProviders"`
	// RuntimeMode is the mode a handoff runs in unless another is chosen, on
	// every provider. A provider plugin may lower it to what it allows.
	RuntimeMode string `json:"runtimeMode"`
	// CLIModels is the model and backup models for each command-line agent, keyed by
	// agent ID. An empty model uses the agent's own default.
	CLIModels map[string]CLIModels `json:"cliModels"`
}

type CLIModels struct {
	Model   string   `json:"model"`
	Backups []string `json:"backups"`
}

// settingsPath is the settings file in dir, the plugin's data folder.
func settingsPath(dir string) string { return filepath.Join(dir, "handoff.json") }

func LoadSettings(dir string) (Settings, error) {
	var h Settings
	if err := store.ReadJSON(settingsPath(dir), &h); err != nil {
		return Settings{}, err
	}
	h.RuntimeMode = cmp.Or(h.RuntimeMode, runmode.Default)
	if h.BackupProviders == nil {
		h.BackupProviders = []string{}
	}
	if h.CLIModels == nil {
		h.CLIModels = map[string]CLIModels{}
	}
	for id, m := range h.CLIModels {
		if m.Backups == nil {
			m.Backups = []string{}
			h.CLIModels[id] = m
		}
	}
	return h, nil
}

func SaveSettings(ctx context.Context, dir string, core Core, h Settings) error {
	agents, err := listAgents(ctx, core)
	if err != nil {
		return err
	}
	ids, err := providerIDs(ctx, dir, core, agents)
	if err != nil {
		return err
	}
	valid := func(id string) bool { return slices.Contains(ids, id) }
	if h.DefaultProvider != "" && !valid(h.DefaultProvider) {
		return fmt.Errorf("%q is not a provider", h.DefaultProvider)
	}
	h.RuntimeMode = cmp.Or(h.RuntimeMode, runmode.Default)
	if !runmode.Valid(h.RuntimeMode) {
		return fmt.Errorf("unknown run mode %q", h.RuntimeMode)
	}
	for _, b := range h.BackupProviders {
		if b != "" && !valid(b) {
			return fmt.Errorf("%q is not a provider", b)
		}
	}
	if h.BackupProviders, err = backups(h.BackupProviders, "", "backup providers"); err != nil {
		return err
	}
	cleaned := map[string]CLIModels{}
	for id, m := range h.CLIModels {
		a, ok := findAgent(agents, id)
		if !ok {
			return fmt.Errorf("%q is not a command-line agent", id)
		}
		model := strings.TrimSpace(m.Model)
		backs, err := backups(m.Backups, model, "backup models for "+a.Name)
		if err != nil {
			return err
		}
		cleaned[id] = CLIModels{Model: model, Backups: backs}
	}
	h.CLIModels = cleaned
	return store.WriteJSON(settingsPath(dir), h)
}

func backups(list []string, primary, what string) ([]string, error) {
	out := []string{}
	for _, b := range list {
		b = strings.TrimSpace(b)
		if b != "" && b != primary && !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	if len(out) > MaxBackups {
		return nil, fmt.Errorf("choose at most %d %s", MaxBackups, what)
	}
	return out, nil
}

// providerIDs returns the IDs that name a provider: the command-line agents,
// the running provider plugins, and the providers already saved, which stay
// valid while their plugin is off.
func providerIDs(ctx context.Context, dir string, core Core, agents []agent) ([]string, error) {
	saved, err := LoadSettings(dir)
	if err != nil {
		return nil, err
	}
	ids, err := core.Contributors(ctx, handoffprovider.Point)
	if err != nil {
		return nil, err
	}
	ids = append(ids, saved.DefaultProvider)
	ids = append(ids, saved.BackupProviders...)
	for _, a := range agents {
		ids = append(ids, a.ID)
	}
	return ids, nil
}

type ProviderStatus struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Plugin is true for a provider plugin's provider, whose own fields are
	// its handoff.providerOptions placement.
	Plugin bool   `json:"plugin"`
	Ready  bool   `json:"ready"`
	Note   string `json:"note"`
}

// Providers lists the providers on this machine and whether each can take a
// handoff right now: the provider plugins whose tool is installed, then the
// command-line agents, which are always listed so they can be set up.
func Providers(ctx context.Context, core Core) ([]ProviderStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ids, err := core.Contributors(ctx, handoffprovider.Point)
	if err != nil {
		return nil, err
	}
	out := pluginProviders(ctx, core, ids)
	agents, err := listAgents(ctx, core)
	if err != nil {
		return nil, err
	}
	return append(out, agentProviders(agents)...), nil
}

type Overview struct {
	Settings  Settings         `json:"settings"`
	Providers []ProviderStatus `json:"providers"`
	// Default is the provider the buttons use: the saved default, or the first
	// provider that is ready. Empty when none is.
	Default string `json:"default"`
	// MaxBackups is how many backup providers, and backup models of each
	// provider, a handoff can fall back to.
	MaxBackups int `json:"maxBackups"`
	// Modes are every run mode, from most restrictive.
	Modes []runmode.Mode `json:"modes"`
}

func Load(ctx context.Context, dir string, core Core) (Overview, error) {
	h, err := LoadSettings(dir)
	if err != nil {
		return Overview{}, err
	}
	providers, err := Providers(ctx, core)
	if err != nil {
		return Overview{}, err
	}
	return Overview{Settings: h, Providers: providers, Default: defaultProvider(h, providers), MaxBackups: MaxBackups, Modes: runmode.Modes}, nil
}

func defaultProvider(h Settings, providers []ProviderStatus) string {
	if h.DefaultProvider != "" {
		return h.DefaultProvider
	}
	for _, p := range providers {
		if p.Ready {
			return p.ID
		}
	}
	return ""
}
