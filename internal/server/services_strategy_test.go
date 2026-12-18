package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// noStrategies are running plugins of which none contributes a strategy.
type noStrategies struct{}

func (noStrategies) RunningManifests() []*manifest.Manifest { return nil }
func (noStrategies) Contributors(string) ([]string, error)  { return []string{}, nil }
func (noStrategies) CallContributor(context.Context, string, string, []json.RawMessage) (json.RawMessage, error) {
	return nil, errors.New("no plugin to call")
}

// oneStrategy is a running plugin "deploy" whose strategy needs a health check.
type oneStrategy struct{ noStrategies }

func (oneStrategy) RunningManifests() []*manifest.Manifest {
	return []*manifest.Manifest{{ID: "deploy", Strategy: &manifest.Strategy{Name: "Blue-green", Requires: manifest.Requirements{Healthcheck: true}}}}
}
func (oneStrategy) Contributors(string) ([]string, error) { return []string{"deploy"}, nil }

var _ = ginkgo.Describe("Service strategies", func() {
	ginkgo.It("require the selected service to meet strategy requirements", func() {
		t := ginkgo.GinkgoTB()
		fakeDocker(t) // its service web has no health check
		root, app := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		composeFile := filepath.Join(root, "compose.yml")
		Expect(os.WriteFile(composeFile, []byte("services: {}\n"), 0o600)).To(Succeed())
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(config.Stack{ID: "dev", Name: "Dev", ComposeFiles: []string{composeFile}, ProjectName: "dev"})
			return nil
		})).To(Succeed())
		stacks := &StackService{d: &Deps{AppDir: app, plugins: oneStrategy{}}}

		view, err := stacks.Strategies("dev")
		Expect(err).NotTo(HaveOccurred())
		Expect(view.Services).To(HaveLen(1))
		Expect(view.Services[0].Choices).To(HaveLen(1))
		Expect(view.Services[0].Choices[0].Missing[0]).To(Equal("a health check"))
		if err := stacks.SetStrategy("dev", "web", "deploy"); err == nil || err.Error() != "Blue-green needs a health check on web" {
			ginkgo.Fail(fmt.Sprintf("SetStrategy = %v", err))
		}
		// Going back to recreate needs nothing.
		Expect(stacks.SetStrategy("dev", "web", "")).To(Succeed())
	})

	ginkgo.It("ask before recreating a service with an unavailable strategy", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		d := &Deps{plugins: noStrategies{}}
		stack := config.Stack{Strategies: map[string]string{"web": "deploy"}}
		_, err := stackUp.withStrategies(d, stack)
		Expect(err).To(MatchError(ContainSubstring("Start the stack with recreate instead")))

		withRecreate := stackUp
		withRecreate.recreate = true
		fallingBack := stack
		fallingBack.StrategyFallback = true
		for name, run := range map[string]func() (stackAction, error){
			"the user chose recreate":    func() (stackAction, error) { return withRecreate.withStrategies(d, stack) },
			"the stack falls back to it": func() (stackAction, error) { return stackUp.withStrategies(d, fallingBack) },
		} {
			docker := fakeDocker(t)
			a, err := run()
			Expect(err).NotTo(HaveOccurred(), "%s", name)
			var lines []string
			project := compose.Project{Name: "demo", Files: []string{filepath.Join(t.TempDir(), "compose.yml")}}
			Expect(a.gated(stack, d.runGates)(project)(ctx, func(line string) { lines = append(lines, line) })).To(Succeed(), "%s", name)
			commands, _ := os.ReadFile(docker)
			Expect(lines[0]).To(ContainSubstring("web's swap strategy, from the deploy plugin, is not running"))
			Expect(lines[0]).To(HaveSuffix("so it is recreated"))
			Expect(string(commands)).To(ContainSubstring(" up -d"), "%s", name)
		}
	})

	ginkgo.It("use Compose directly when no strategy is selected", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		d := &Deps{plugins: noStrategies{}}
		a, err := stackUp.withStrategies(d, config.Stack{})
		Expect(err).NotTo(HaveOccurred())
		docker := fakeDocker(t)
		project := compose.Project{Name: "demo", Files: []string{filepath.Join(t.TempDir(), "compose.yml")}}
		Expect(a.operation(project)(ctx, func(string) {})).To(Succeed())
		if commands, _ := os.ReadFile(docker); strings.TrimSpace(string(commands)) != "compose -p demo -f "+project.Files[0]+" up -d --remove-orphans" {
			ginkgo.Fail(fmt.Sprintf("commands:\n%s", commands))
		}
	})
})
