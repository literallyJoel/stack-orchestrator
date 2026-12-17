package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func fakeEditors(t testing.TB, binaries ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the editor command")
	}
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + args + "'\n"
	for _, name := range binaries {
		Expect(os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755)).To(Succeed())
	}
	// sysenv also searches system locations outside PATH.
	original := editors
	editors = slices.Clone(editors)
	t.Cleanup(func() { editors = original })
	for i := range editors {
		editors[i].commands = []string{filepath.Join(dir, editors[i].commands[0])}
		editors[i].paths = func(string) []string { return nil }
	}
	t.Setenv("PATH", dir)
	t.Setenv("HOME", t.TempDir())
	return args
}

func readArgs(t testing.TB, file string) []string {
	t.Helper()
	data, err := os.ReadFile(file)
	Expect(err).NotTo(HaveOccurred())
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

var _ = ginkgo.Describe("Editor selection", func() {
	ginkgo.It("keeps the saved editor", func() {
		t := ginkgo.GinkgoTB()
		fakeEditors(t, "zed")
		Expect(Choose(VSCode).ID).To(Equal(VSCode))
		if got := Choose(Zed); got.ID != Zed || !got.Installed {
			ginkgo.Fail(fmt.Sprintf("Choose(zed) = %+v, want installed Zed", got))
		}
	})

	ginkgo.It("selects an installed editor when none is saved", func() {
		t := ginkgo.GinkgoTB()
		fakeEditors(t, "zed")
		got := Choose("")
		Expect(got.Installed).To(BeTrue())
		Expect(got.ID).To(Equal(Zed))
	})

	ginkgo.It("opens the local path", func() {
		t := ginkgo.GinkgoTB()
		args := fakeEditors(t, "zed")
		dir := t.TempDir()
		Expect(Open(context.Background(), Zed, dir)).To(Succeed())
		if got := readArgs(t, args); !slices.Equal(got, []string{dir}) {
			ginkgo.Fail(fmt.Sprintf("zed args = %q, want %q", got, dir))
		}
	})

	ginkgo.It("opens a remote path using the editor’s address format", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		args := fakeEditors(t, "zed", "code")
		Expect(OpenRemote(context.Background(), Zed, "ssh://user@vps", "/srv/app")).To(Succeed())
		if got := readArgs(t, args); !slices.Equal(got, []string{"ssh://user@vps/srv/app"}) {
			ginkgo.Fail(fmt.Sprintf("zed args = %q", got))
		}
		Expect(OpenRemote(ctx, VSCode, "ssh-remote+vps", "/srv/app")).To(Succeed())
		if got := readArgs(t, args); !slices.Equal(got, []string{"--remote", "ssh-remote+vps", "/srv/app"}) {
			ginkgo.Fail(fmt.Sprintf("VS Code args = %q", got))
		}
	})

	ginkgo.It("identifies a missing editor", func() {
		t := ginkgo.GinkgoTB()
		fakeEditors(t, "zed")
		err := Open(context.Background(), VSCode, t.TempDir())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("VS Code isn't installed"))
	})
})
