package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/desktopapi"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeHost answers the commands an install runs on the host, and records them.
type fakeHost struct {
	missing []string // tools checkCommand reports as missing
	ran     []string
}

func (h *fakeHost) run(_ context.Context, command string, _ []byte) (desktopapi.RunResult, error) {
	h.ran = append(h.ran, command)
	switch {
	case command == checkCommand:
		var out strings.Builder
		for _, tool := range h.missing {
			out.WriteString("missing: " + tool + "\n")
		}
		return desktopapi.RunResult{Stdout: "Welcome to the VPS\n" + out.String()}, nil
	case strings.Contains(command, " install-server 'platform'"):
		return desktopapi.RunResult{Stdout: "platform: linux amd64\n"}, nil
	case strings.HasSuffix(command, " install-service"):
		return desktopapi.RunResult{Stdout: "Installed the service and started it.\n"}, nil
	}
	return desktopapi.RunResult{Stdout: "Installed v1.2.3\n"}, nil
}

// fakeApp answers the desktop API calls an install makes.
type fakeApp struct {
	answer *string // the user's answer to the folder prompt; nil cancels
	asked  int
}

func (a *fakeApp) Call(_ context.Context, method string, result any, _ ...any) error {
	var value any
	switch method {
	case "prompt.ask":
		a.asked++
		value = a.answer
	case "server.build":
		value = desktopapi.ServerBuild{Release: "1.2.3", Contract: "c0ffee"}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, result)
}

func ptr(s string) *string { return &s }

var _ = ginkgo.Describe("SSH installation", func() {
	ginkgo.It("lists missing Docker prerequisites without installing", func(ctx ginkgo.SpecContext) {
		h := &fakeHost{missing: []string{"docker", "git"}}
		app := &fakeApp{answer: ptr("")}
		result, err := installServer(ctx, app, h.run, func(string) {})
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Missing).To(HaveLen(2))
		Expect(result.Missing[0]).To(ContainSubstring("Docker Engine"))
		Expect(result.Missing[1]).To(ContainSubstring("git"))
		Expect(result.Command).To(Equal(""))
		Expect(app.asked).To(BeNumerically("==", 0), "the user was asked where to install on a host that can't run the server")
		for _, command := range h.ran {
			Expect(command).NotTo(ContainSubstring("'download'"))
			Expect(command).NotTo(ContainSubstring("'upload'"))
			Expect(command).NotTo(HaveSuffix(" install-service"))
		}
	})

	ginkgo.It("installs the server before the service on a ready host", func(ctx ginkgo.SpecContext) {
		h := &fakeHost{}
		app := &fakeApp{answer: ptr("/opt/so bin/")}
		var progress []string
		result, err := installServer(ctx, app, h.run, func(line string) { progress = append(progress, line) })
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Missing).To(BeEmpty())
		Expect(result.Command).To(Equal(`'/opt/so bin/stack-orchestrator-server'`))
		// The install checks the host, downloads the release as a new install,
		// and only then sets up the service.
		steps := []string{checkCommand, " install-server 'platform'", " install-server 'download'", " install-service"}
		var at []int
		for _, step := range steps {
			i := slices.IndexFunc(h.ran, func(command string) bool { return strings.Contains(command, step) })
			Expect(i).To(BeNumerically(">=", 0))
			at = append(at, i)
		}
		Expect(slices.IsSorted(at)).To(BeTrue())
		download := h.ran[at[2]]
		Expect(download).To(HavePrefix("NEW_INSTALL=1 "), "the server was installed over a server the host does not have")
		for _, want := range []string{`'/opt/so bin/stack-orchestrator-server'`, "releases/download/v1.2.3", "c0ffee"} {
			Expect(strings.ReplaceAll(download, `'\''`, "'")).To(ContainSubstring(want))
		}
		Expect(len(progress)).To(BeNumerically(">=", 3))
		Expect(progress[len(progress)-1]).To(Equal("Installed the service and started it."))
	})

	ginkgo.It("installs nothing when the folder prompt is cancelled", func(ctx ginkgo.SpecContext) {
		h := &fakeHost{}
		Expect(installServer(ctx, &fakeApp{}, h.run, func(string) {})).Error().To(MatchError(ContainSubstring("cancelled")))
		if slices.ContainsFunc(h.ran, func(command string) bool { return strings.Contains(command, "'download'") }) {
			ginkgo.Fail("the server was installed after the user cancelled")
		}
	})

	ginkgo.It("validates installation folders", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		home := t.TempDir()
		t.Setenv("HOME", home)
		for answer, want := range map[string]string{
			"":                  home + "/.local/bin/stack-orchestrator-server",
			"~/bin":             home + "/bin/stack-orchestrator-server",
			"/usr/local/bin/":   "/usr/local/bin/stack-orchestrator-server",
			"  /opt/it's here ": "/opt/it's here/stack-orchestrator-server",
		} {
			dir, err := askInstallDir(ctx, &fakeApp{answer: ptr(answer)})
			Expect(err).NotTo(HaveOccurred())
			// The saved command must expand ~ and preserve the entire path as one argument.
			out, err := exec.Command("sh", "-c", "set -- "+serverWord(dir)+"; test \"$#\" = 1 && printf %s \"$1\"").Output()
			Expect(err).NotTo(HaveOccurred())
			Expect(string(out)).To(Equal(want))
		}
		for _, answer := range []string{"bin", "../bin", "/opt\nbin"} {
			Expect(askInstallDir(ctx, &fakeApp{answer: ptr(answer)})).Error().To(HaveOccurred(), "the folder %q was accepted", answer)
		}
	})

	ginkgo.It("stops on a failed prerequisite check", func(ctx ginkgo.SpecContext) {
		attempts := 0
		run := func(context.Context, string, []byte) (desktopapi.RunResult, error) {
			attempts++
			return desktopapi.RunResult{ExitCode: 1, Stderr: "profile failed\n"}, nil
		}
		_, err := installServer(ctx, &fakeApp{}, run, func(string) {})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("profile failed"))
		Expect(attempts).To(BeNumerically("==", 1))
	})
})
