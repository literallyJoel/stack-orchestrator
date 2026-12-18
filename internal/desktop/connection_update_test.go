package desktop

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/serverinstall"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func setSourceDir(t testing.TB, dir string) {
	old := sourceDir
	sourceDir = dir
	t.Cleanup(func() { sourceDir = old })
}

var _ = ginkgo.Describe("Server updates", func() {
	ginkgo.It("flags a server from another build", func() {
		t := ginkgo.GinkgoTB()
		local, remote := thisComputer, Target{ID: "vps", Transport: "ssh"}
		Expect(serverUpdate(remote, rpc.Hello{Contract: serverContract})).To(BeNil(), "a server with the same contract was offered an update")
		u := serverUpdate(remote, rpc.Hello{Version: "v0.1.0"})
		Expect(u).NotTo(BeNil())
		Expect(u.ServerVersion).To(Equal("v0.1.0"))
		Expect(u.Automatic).To(BeFalse())
		Expect(u.Manual).To(ContainSubstring("vps"))
		if u := serverUpdate(local, rpc.Hello{}); u == nil || !u.Automatic {
			ginkgo.Fail(fmt.Sprintf("the server on this computer can be restarted with this build: %+v", u))
		}

		checkout, err := filepath.Abs("../..")
		Expect(err).NotTo(HaveOccurred())
		setSourceDir(t, checkout)
		if u := serverUpdate(remote, rpc.Hello{}); u == nil || !u.Automatic || u.Source != checkout {
			ginkgo.Fail(fmt.Sprintf("a development build with its checkout can build the server: %+v", u))
		}
		setSourceDir(t, t.TempDir())
		if u := serverUpdate(remote, rpc.Hello{}); u == nil || u.Automatic || u.Source != "" {
			ginkgo.Fail(fmt.Sprintf("a folder that is not the checkout was used to build the server: %+v", u))
		}
	})

	ginkgo.It("builds a server matching the app contract", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		if testing.Short() {
			ginkgo.Skip("builds the server")
		}
		checkout, err := filepath.Abs("../..")
		Expect(err).NotTo(HaveOccurred())
		bin := filepath.Join(t.TempDir(), "stack-orchestrator-server")
		Expect(serverinstall.BuildServer(ctx, checkout, runtime.GOOS, runtime.GOARCH, bin)).To(Succeed())
		out, err := exec.Command(bin, "contract").Output() // #nosec G204 -- The test runs the server it just built.
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.TrimSpace(string(out))).To(Equal(serverContract))
	})
})
