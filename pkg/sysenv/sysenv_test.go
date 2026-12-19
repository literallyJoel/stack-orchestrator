package sysenv

import (
	"os"
	"path/filepath"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Shell path", func() {
	ginkgo.It("ignores output from shell startup files", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		shell := filepath.Join(dir, "fake-shell")
		// Stands in for a login shell whose startup files print a greeting and
		// set PATH, then runs the command it is given.
		script := "#!/bin/sh\necho 'Welcome back'\nshift\nPATH=/from/login:/usr/bin\nexport PATH\nexec /bin/sh -c \"$@\"\n"
		Expect(os.WriteFile(shell, []byte(script), 0o755)).To(Succeed())
		Expect(shellPath(shell)).To(Equal("/from/login:/usr/bin"))
	})

	ginkgo.It("returns an empty path on shell failure", func() {
		t := ginkgo.GinkgoTB()
		Expect(shellPath(filepath.Join(t.TempDir(), "missing"))).To(Equal(""))
	})
})
