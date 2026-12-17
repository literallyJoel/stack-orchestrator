package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeDocker puts a docker on PATH whose Compose project has the service web,
// and returns the file it writes each command into.
func fakeDocker(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\necho \"$*\" >> \"$DOCKER_LOG\"\ncase \"$*\" in *\" config \"*) printf '{\"services\":{\"web\":{}}}';; esac\n"
	Expect(os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700)).To(Succeed())
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_LOG", filepath.Join(dir, "log"))
	return filepath.Join(dir, "log")
}

var _ = ginkgo.Describe("Stack gates", func() {
	ginkgo.It("run before and after Compose starts", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		project := compose.Project{Name: "demo", Files: []string{filepath.Join(t.TempDir(), "compose.yml")}}
		for _, refuseAt := range []string{"", gates.StackBeforeUp} {
			log := fakeDocker(t)
			var ran []string
			gate := func(_ context.Context, _ config.Stack, point string, services []string, _ func(string)) error {
				ran = append(ran, point+" "+strings.Join(services, ","))
				if point == refuseAt {
					return errors.New("refused")
				}
				return nil
			}
			err := stackUp.gated(config.Stack{}, gate)(project)(ctx, func(string) {})
			commands, _ := os.ReadFile(log)
			started := strings.Contains(string(commands), " up -d")
			if refuseAt == "" && (err != nil || !started || !slices.Equal(ran, []string{"stack.beforeUp web", "stack.afterUp web"})) {
				ginkgo.Fail(fmt.Sprintf("up = %v, gates %v, commands:\n%s", err, ran, commands))
			}
			// A refusal before the stack starts leaves it as it was.
			if refuseAt != "" && (err == nil || started || len(ran) != 1) {
				ginkgo.Fail(fmt.Sprintf("up with a refusing gate = %v, gates %v, commands:\n%s", err, ran, commands))
			}
		}
	})

	ginkgo.It("retain their order when a stack is edited", func() {
		t := ginkgo.GinkgoTB()
		fakeDocker(t)
		root, app := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		composeFile := filepath.Join(root, "compose.yml")
		Expect(os.WriteFile(composeFile, []byte("services: {}\n"), 0o600)).To(Succeed())
		stack := config.Stack{ID: "dev", Name: "Dev", ComposeFiles: []string{composeFile}}
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(stack)
			return nil
		})).To(Succeed())
		d := &Deps{AppDir: app}
		stacks, settings := &StackService{d: d}, &SettingsService{d: d}
		order := func() []string {
			t.Helper()
			set, err := config.LoadSettings(root)
			Expect(err).NotTo(HaveOccurred())
			saved, err := set.FindStack(stack.ID)
			Expect(err).NotTo(HaveOccurred())
			return saved.GateOrder[gates.StackBeforeUp]
		}

		Expect(stacks.SetGateOrder(stack.ID, gates.StackBeforeUp, []string{"b", "a"})).To(Succeed())
		// The stack form saves the stack without its gate order.
		Expect(settings.SaveStack(stack)).To(Succeed())
		if got := order(); !slices.Equal(got, []string{"b", "a"}) {
			ginkgo.Fail(fmt.Sprintf("order after saving the stack = %v", got))
		}
		if err := stacks.SetGateOrder(stack.ID, gates.StackBeforeUp, nil); err != nil || order() != nil {
			ginkgo.Fail(fmt.Sprintf("order after clearing = %v, %v", order(), err))
		}
		Expect(stacks.SetGateOrder(stack.ID, "stack.sometime", []string{"a"})).To(HaveOccurred(), "an unknown point was accepted")
	})
})
