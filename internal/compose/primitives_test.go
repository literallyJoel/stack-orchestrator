package compose

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// sampleProject is a small Compose project run by the docker on this machine:
// web becomes healthy at once, sick never does and plain has no health check.
// The test is skipped where docker cannot be reached, and the project's
// containers and network are removed after it.
func sampleProject(t testing.TB) Project {
	t.Helper()
	if exec.Command("docker", "info").Run() != nil {
		t.Skip("docker is not available")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yml")
	yml := `services:
  web:
    image: alpine:latest
    command: ["sh", "-c", "trap 'exit 0' TERM; sleep 600 & wait"]
    environment:
      RELEASE: "${RELEASE:-1}"
    healthcheck:
      test: ["CMD", "true"]
      interval: 1s
  sick:
    image: alpine:latest
    command: ["sleep", "600"]
    healthcheck:
      test: ["CMD", "false"]
      interval: 1s
      retries: 1
  plain:
    image: alpine:latest
    command: ["sleep", "600"]
    stop_grace_period: 1s
`
	Expect(os.WriteFile(file, []byte(yml), 0o600)).To(Succeed())
	st := Project{Name: "so-primitives-" + filepath.Base(dir), Files: []string{file}}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = Command(st, "down", "--volumes", "--remove-orphans", "--timeout", "1")(ctx, func(string) {})
	})
	Expect(Up(st)(t.Context(), func(string) {})).To(Succeed())
	return st
}

func containers(t testing.TB, st Project, service string) []string {
	t.Helper()
	out, err := run(t.Context(), st, "ps", "--all", "--quiet", service)
	Expect(err).NotTo(HaveOccurred())
	return strings.Fields(string(out))
}

var _ = ginkgo.Describe("Container lifecycle", func() {
	ginkgo.It("starts replacements alongside existing containers with the current configuration", ginkgo.Label("docker"), func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		st := sampleProject(t)
		before := containers(t, st, "web")

		st.Env = []string{"RELEASE=2"}
		got, err := StartAlongside(ctx, st, "web", func(string) {})
		Expect(err).NotTo(HaveOccurred())
		Expect(slices.Equal(got.Old, before)).To(BeTrue())
		Expect(got.New).To(HaveLen(1))
		for id, release := range map[string]string{got.Old[0]: "RELEASE=1", got.New[0]: "RELEASE=2"} {
			out, err := st.Docker(ctx, "inspect", "--format", "{{.State.Status}} {{range .Config.Env}}{{.}} {{end}}", id)
			Expect(err).NotTo(HaveOccurred())
			Expect(out).To(HavePrefix("running "))
			Expect(out).To(ContainSubstring(release))
		}
	})

	ginkgo.It("removes only the failed replacement", ginkgo.Label("docker"), func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		st := sampleProject(t)
		before := containers(t, st, "web")
		override := filepath.Join(t.TempDir(), "broken.yml")
		Expect(os.WriteFile(override, []byte("services:\n  web:\n    command: [/missing-command]\n"), 0o600)).To(Succeed())
		st.Files = append(st.Files, override)
		Expect(StartAlongside(ctx, st, "web", func(string) {})).Error().To(HaveOccurred(), "started a container with a missing executable")
		if after := containers(t, st, "web"); !slices.Equal(after, before) {
			ginkgo.Fail(fmt.Sprintf("containers after the failed start = %v, want %v", after, before))
		}
	})

	ginkgo.It("excludes one-off tasks from replacements", ginkgo.Label("docker"), func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		st := sampleProject(t)
		before := containers(t, st, "web")
		task, err := run(specCtx, st, "run", "--detach", "--rm", "--no-deps", "web")
		Expect(err).NotTo(HaveOccurred())
		ginkgo.DeferCleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_, _ = st.Docker(ctx, "stop", strings.TrimSpace(string(task)))
		})
		got, err := StartAlongside(specCtx, st, "web", func(string) {})
		Expect(err).NotTo(HaveOccurred())
		Expect(slices.Equal(got.Old, before)).To(BeTrue())
		Expect(got.New).To(HaveLen(1))
		Expect(containers(t, st, "web")).To(HaveLen(3))
	})

	ginkgo.It("waits for health and handles services without a health check", ginkgo.Label("docker"), func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		st := sampleProject(t)
		Expect(WaitHealthy(ctx, st, containers(t, st, "web"), 30*time.Second)).To(Succeed())
		Expect(WaitHealthy(ctx, st, containers(t, st, "plain"), 30*time.Second)).To(Succeed())
		if err := WaitHealthy(ctx, st, containers(t, st, "sick"), 30*time.Second); err == nil || !strings.Contains(err.Error(), "is unhealthy") {
			ginkgo.Fail(fmt.Sprintf("sick: %v", err))
		}
		if err := WaitHealthy(ctx, st, containers(t, st, "sick"), 0); err == nil || !strings.Contains(err.Error(), "not healthy within 0s") {
			ginkgo.Fail(fmt.Sprintf("timeout: %v", err))
		}
	})

	ginkgo.It("stops and removes only containers owned by the stack", ginkgo.Label("docker"), func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		st := sampleProject(t)
		plain := containers(t, st, "plain")
		Expect(StopContainers(ctx, st, plain, func(string) {})).To(Succeed())
		Expect(containers(t, st, "plain")).To(BeEmpty())

		other := st
		other.Name += "-other"
		if err := StopContainers(ctx, other, containers(t, st, "web"), func(string) {}); err == nil || !strings.Contains(err.Error(), "is not a container of the stack") {
			ginkgo.Fail(fmt.Sprintf("another stack's container: %v", err))
		}
		Expect(containers(t, st, "web")).To(HaveLen(1), "stopped another stack's container")
	})

	ginkgo.It("runs a one-off task with the service image and environment", ginkgo.Label("docker"), func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		st := sampleProject(t)
		var lines []string
		log := func(line string) { lines = append(lines, line) }
		Expect(RunOneOff(st, "web", []string{"sh", "-c", "echo release $RELEASE"})(ctx, log)).To(Succeed())
		Expect(lines).To(ContainElement("release 1"))
		if err := RunOneOff(st, "web", []string{"sh", "-c", "exit 3"})(ctx, log); err == nil || !strings.Contains(err.Error(), "exit status 3") {
			ginkgo.Fail(fmt.Sprintf("a failing command: %v", err))
		}
		Expect(containers(t, st, "web")).To(HaveLen(1))
	})

	ginkgo.It("stops only the one-off container on cancellation", ginkgo.Label("docker"), func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		st := sampleProject(t)
		before := containers(t, st, "plain")
		ctx, cancel := context.WithTimeout(specCtx, 15*time.Second)
		defer cancel()
		run := RunOneOff(st, "plain", []string{"sh", "-c", "echo ready; sleep 30"})
		err := run(ctx, func(line string) {
			if line == "ready" {
				cancel()
			}
		})
		Expect(err).To(MatchError(context.Canceled))
		if after := containers(t, st, "plain"); !slices.Equal(after, before) {
			ginkgo.Fail(fmt.Sprintf("containers after cancellation = %v, want %v", after, before))
		}
	})
})
