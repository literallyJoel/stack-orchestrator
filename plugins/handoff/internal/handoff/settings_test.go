package handoff

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeCore stands in for the core API, with these plugins contributing the
// provider point. Its agents plugin lists Claude Code, signed in, and Codex and
// OpenCode, not installed, and records each prompt it runs, failing on the
// model "broken". The real plugins are tested together in internal/server.
type fakeCore struct {
	plugins []string
	ran     []string // "<agent> <folder> <mode> <model>: <prompt>"
}

func noPlugins() *fakeCore { return &fakeCore{} }

func providerPlugins(ids ...string) *fakeCore { return &fakeCore{plugins: ids} }

func (c *fakeCore) Contributors(context.Context, string) ([]string, error) { return c.plugins, nil }

func (*fakeCore) CallContributor(context.Context, string, string, any, ...any) error {
	return errors.New("no provider plugin is called in this package's tests")
}

func (c *fakeCore) Call(_ context.Context, method string, result any, args ...any) error {
	switch method {
	case "agents.Status":
		*result.(*[]agent) = []agent{{ID: "claude", Name: "Claude Code", Installed: true, SignedIn: true}, {ID: "codex", Name: "Codex"}, {ID: "opencode", Name: "OpenCode"}}
		return nil
	case "agents.RunPrompt":
		c.ran = append(c.ran, fmt.Sprintf("%s %s %s %s: %s", args[:5]...))
		if args[3] == "broken" {
			return errors.New("exit status 1")
		}
		return nil
	}
	return fmt.Errorf("unexpected call %s", method)
}

var _ = ginkgo.Describe("Handoff settings", func() {
	ginkgo.It("retain the default and two ordered backups", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		h, err := LoadSettings(app)
		Expect(err).NotTo(HaveOccurred())
		Expect(h.DefaultProvider).To(Equal(""))
		Expect(h.RuntimeMode).To(Equal(runmode.Default))
		Expect(h.BackupProviders).To(BeEmpty())
		Expect(SaveSettings(ctx, app, noPlugins(), Settings{DefaultProvider: "claude", BackupProviders: []string{"codex", "", "codex", "opencode"}})).To(Succeed())
		h, _ = LoadSettings(app)
		Expect(h.DefaultProvider).To(Equal("claude"))
		Expect(slices.Equal(h.BackupProviders, []string{"codex", "opencode"})).To(BeTrue())
		Expect(SaveSettings(ctx, app, providerPlugins("plugin"), Settings{DefaultProvider: "claude", BackupProviders: []string{"codex", "opencode", "plugin"}})).To(HaveOccurred(), "three backup providers were accepted")
		Expect(SaveSettings(ctx, app, noPlugins(), Settings{DefaultProvider: "nonsense"})).To(HaveOccurred(), "an unknown default was accepted")
	})

	ginkgo.It("retain a disabled provider", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		Expect(SaveSettings(ctx, app, providerPlugins("plugin"), Settings{DefaultProvider: "plugin"})).To(Succeed())
		Expect(SaveSettings(ctx, app, noPlugins(), Settings{DefaultProvider: "plugin", BackupProviders: []string{"claude"}})).To(Succeed())
		Expect(SaveSettings(ctx, app, noPlugins(), Settings{DefaultProvider: "claude", BackupProviders: []string{"other"}})).To(HaveOccurred(), "a plugin that is neither running nor saved was accepted")
	})

	ginkgo.It("trim CLI model names and limit backups", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		err := SaveSettings(ctx, app, noPlugins(), Settings{DefaultProvider: "claude", CLIModels: map[string]CLIModels{
			"claude": {Model: " opus ", Backups: []string{"sonnet", "opus", "haiku", "x"}},
		}})
		Expect(err).To(HaveOccurred(), "three backup models were accepted")
		Expect(SaveSettings(ctx, app, noPlugins(), Settings{DefaultProvider: "claude", CLIModels: map[string]CLIModels{
			"claude": {Model: " opus ", Backups: []string{"sonnet", "opus", ""}},
		}})).To(Succeed())
		h, _ := LoadSettings(app)
		got := h.CLIModels["claude"]
		Expect(got.Model).To(Equal("opus"))
		Expect(slices.Equal(got.Backups, []string{"sonnet"})).To(BeTrue())
		Expect(SaveSettings(ctx, app, providerPlugins("plugin"), Settings{DefaultProvider: "plugin", CLIModels: map[string]CLIModels{"plugin": {Model: "x"}}})).To(HaveOccurred(), "a provider plugin accepted as a command-line agent")
	})

	ginkgo.It("prefer the saved default and then the first ready provider", func() {
		providers := []ProviderStatus{{ID: "claude"}, {ID: "codex", Ready: true}, {ID: "opencode", Ready: true}}
		Expect(defaultProvider(Settings{}, providers)).To(Equal("codex"))
		Expect(defaultProvider(Settings{DefaultProvider: "claude"}, providers)).To(Equal("claude"))
		Expect(defaultProvider(Settings{}, providers[:1])).To(Equal(""))
	})
})
