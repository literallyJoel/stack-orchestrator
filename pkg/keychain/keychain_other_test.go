//go:build !darwin

package keychain

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("File-based keychain", func() {
	// Without secret-tool on PATH, secrets are kept in a private file.
	ginkgo.It("round-trips secrets with private file permissions", func() {
		t := ginkgo.GinkgoTB()
		t.Setenv("PATH", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())

		Expect(Load("Stack Orchestrator Test", "default")).Error().To(MatchError(ErrNotFound))
		Expect(Save("Stack Orchestrator Test", "default", "s3cret\nwith newline\n")).To(Succeed())
		got, err := Load("Stack Orchestrator Test", "default")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal("s3cret\nwith newline\n"))
		info, err := os.Stat(filePath("Stack Orchestrator Test", "default"))
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm()).To(BeNumerically("==", 0o600))
		if dir, _ := os.Stat(fileDir()); dir.Mode().Perm() != 0o700 {
			ginkgo.Fail(fmt.Sprintf("secret folder mode = %o, want 700", dir.Mode().Perm()))
		}
		Expect(Delete("Stack Orchestrator Test", "default")).To(Succeed())
		Expect(Load("Stack Orchestrator Test", "default")).Error().To(MatchError(ErrNotFound))
		Expect(Delete("Stack Orchestrator Test", "default")).To(Succeed())
	})

	ginkgo.It("keeps derived file names inside the keychain folder", func() {
		Expect(filepath.Base(filePath("../../etc", "a/b"))).To(Equal("------etc.a-b"))
	})
})
