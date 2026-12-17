//go:build !darwin

package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeTerminal stands in for TERMINAL, and returns a file for the command
// it runs to write to.
func fakeTerminal(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	// Drops the -e flag and runs the rest, with no one at the keyboard to
	// press Enter.
	fake := filepath.Join(dir, "fake-term")
	Expect(os.WriteFile(fake, []byte("#!/bin/sh\n[ \"$1\" = -e ] || exit 9\nshift\nexec \"$@\" </dev/null\n"), 0o755)).To(Succeed())
	t.Setenv("TERMINAL", fake)
	return filepath.Join(dir, "out")
}

func waitForFile(file, want string) {
	ginkgo.GinkgoHelper()
	Eventually(func() ([]byte, error) { return os.ReadFile(file) }, 5*time.Second, 20*time.Millisecond).Should(Equal([]byte(want)))
}

var _ = ginkgo.Describe("Terminal launch", func() {
	ginkgo.It("runs the command in the configured terminal", func() {
		t := ginkgo.GinkgoTB()
		out := fakeTerminal(t)
		Expect(openTerminal("printf %s " + shell.Quote("it's here") + " > " + shell.Quote(out))).To(Succeed())
		waitForFile(out, "it's here")
	})

	ginkgo.It("uses the server transport for sign-in", func() {
		t := ginkgo.GinkgoTB()
		remoteDir := shortTempDir(t)
		stopServer(t, remoteDir)
		conn := connectThrough(t, fakeTransport{remoteDir: remoteDir, security: secured})
		out := fakeTerminal(t)
		Expect((&PluginService{c: conn}).OpenTerminal(`printf %s "$VIA" > ` + shell.Quote(out))).To(Succeed())
		waitForFile(out, "fake")
	})
})
