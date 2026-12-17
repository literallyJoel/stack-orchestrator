//go:build !darwin

package desktop

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// clientArchive writes a release archive of the app holding program, and
// returns its path.
func clientArchive(t testing.TB, program string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), clientAsset)
	f, err := os.Create(path)
	Expect(err).NotTo(HaveOccurred())
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	Expect(tw.WriteHeader(&tar.Header{Name: clientInArchive, Mode: 0o755, Size: int64(len(program))})).To(Succeed())
	Expect(tw.Write([]byte(program))).Error().NotTo(HaveOccurred())
	for _, c := range []interface{ Close() error }{tw, gz, f} {
		Expect(c.Close()).To(Succeed())
	}
	return path
}

// appReporting is an app whose "server version" prints version.
func appReporting(version string) string {
	return "#!/bin/sh\n[ \"$1 $2\" = 'server version' ] && echo " + version + "\n"
}

var _ = ginkgo.Describe("Desktop updates", func() {
	ginkgo.It("replaces the executable when installing a release", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		exe := filepath.Join(dir, "stack-orchestrator")
		Expect(os.WriteFile(exe, []byte("old"), 0o700)).To(Succeed())

		// A release that is not the one asked for is not installed.
		Expect(installClient(clientArchive(t, appReporting("v0.4.0")), exe, "v0.5.0")).Error().To(MatchError(ContainSubstring("not v0.5.0")))
		argv, err := installClient(clientArchive(t, appReporting("v0.5.0")), exe, "v0.5.0")
		Expect(err).NotTo(HaveOccurred())
		if data, err := os.ReadFile(exe); err != nil || string(data) != appReporting("v0.5.0") || len(argv) == 0 || argv[0] != exe {
			ginkgo.Fail(fmt.Sprintf("installed %q, started with %q", data, argv))
		}
		if entries, err := os.ReadDir(dir); err != nil || !slices.EqualFunc(entries, []string{"stack-orchestrator"}, func(e os.DirEntry, name string) bool { return e.Name() == name }) {
			ginkgo.Fail(fmt.Sprintf("the app's folder holds %v", entries))
		}
	})

	ginkgo.It("explains why the replacement cannot be staged", func() {
		t := ginkgo.GinkgoTB()
		// A file in place of the destination directory fails for every user,
		// including root, which can bypass read-only directory permissions.
		file := filepath.Join(t.TempDir(), "occupied")
		Expect(os.WriteFile(file, []byte("original"), 0o600)).To(Succeed())
		exe := filepath.Join(file, "stack-orchestrator")
		Expect(installClient(clientArchive(t, appReporting("v0.5.0")), exe, "v0.5.0")).Error().To(MatchError(ContainSubstring("release page")))
	})
})
