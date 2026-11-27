package server

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// shortDir is a folder whose socket path fits the system's limit, which a
// test's own temporary folder can exceed on macOS.
func shortDir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "so-")
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(func() {
		Expect(os.RemoveAll(dir)).To(Succeed())
	})
	return dir
}

var _ = ginkgo.Describe("Server daemon", func() {
	ginkgo.It("serves calls over its socket", func() {
		t := ginkgo.GinkgoTB()
		appDir := shortDir(t)
		served := make(chan error, 1)
		go func() { served <- Serve(appDir) }()

		var nc net.Conn
		Eventually(func() error {
			var err error
			nc, err = Dial(appDir)
			return err
		}, 5*time.Second, 20*time.Millisecond).Should(Succeed())
		c, err := rpc.NewClient(context.Background(), nc, nil)
		Expect(err).NotTo(HaveOccurred())
		defer c.Close()

		info, err := os.Stat(SocketPath(appDir))
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm()).To(BeNumerically("==", 0o600))
		Expect(c.Hello().AppDir).To(Equal(appDir))
		Expect(c.Hello().PID).To(Equal(os.Getpid()))

		Expect(Serve(appDir)).To(MatchError(ErrRunning))

		ctx := context.Background()
		var si ServerInfo
		if err := c.Call(ctx, "ServerService.Info", &si); err != nil || si.Clients != 1 {
			ginkgo.Fail(fmt.Sprintf("Info = %+v, %v", si, err))
		}
		Expect(os.WriteFile(filepath.Join(appDir, "compose.yml"), nil, 0o600)).To(Succeed())
		var listing Listing
		Expect(c.Call(ctx, "FilesService.List", &listing, appDir)).To(Succeed())
		found := false
		for _, e := range listing.Entries {
			found = found || e.Name == "compose.yml" && !e.Dir
		}
		Expect(found).To(BeTrue())
		Expect(listing.Path).To(Equal(appDir))
		var settings SettingsView
		if err := c.Call(ctx, "SettingsService.Get", &settings); err != nil || settings.WorkspaceRoot != "" {
			ginkgo.Fail(fmt.Sprintf("Get = %+v, %v", settings, err))
		}

		Expect(c.Call(ctx, "ServerService.Stop", nil, false)).To(Succeed())
		select {
		case err := <-served:
			Expect(err).NotTo(HaveOccurred())
		case <-time.After(5 * time.Second):
			ginkgo.Fail("server did not stop")
		}
		Expect(os.Stat(SocketPath(appDir))).Error().To(MatchError(os.ErrNotExist))
	})

	ginkgo.It("rejects relative paths when listing files", func() {
		t := ginkgo.GinkgoTB()
		f := &FilesService{d: &Deps{AppDir: t.TempDir()}}
		Expect(f.List("relative/path")).Error().To(HaveOccurred(), "relative path was listed")
	})
})
