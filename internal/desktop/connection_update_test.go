package desktop

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/serverinstall"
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
		Expect(serverUpdate(remote, rpc.Hello{Contract: serverContract}, "")).To(BeNil(), "a server with the same contract was offered an update")
		u := serverUpdate(remote, rpc.Hello{Version: "v0.1.0"}, "")
		Expect(u).NotTo(BeNil())
		Expect(u.ServerVersion).To(Equal("v0.1.0"))
		Expect(u.Required).To(BeTrue())
		Expect(u.UpdateApp).To(BeFalse())
		Expect(u.Automatic).To(BeFalse())
		Expect(u.Manual).To(ContainSubstring("vps"))
		if u := serverUpdate(local, rpc.Hello{}, ""); u == nil || !u.Automatic {
			ginkgo.Fail(fmt.Sprintf("the server on this computer can be restarted with this build: %+v", u))
		}

		checkout, err := filepath.Abs("../..")
		Expect(err).NotTo(HaveOccurred())
		setSourceDir(t, checkout)
		if u := serverUpdate(remote, rpc.Hello{}, ""); u == nil || !u.Automatic || u.Source != checkout {
			ginkgo.Fail(fmt.Sprintf("a development build with its checkout can build the server: %+v", u))
		}
		setSourceDir(t, t.TempDir())
		if u := serverUpdate(remote, rpc.Hello{}, ""); u == nil || u.Automatic || u.Source != "" {
			ginkgo.Fail(fmt.Sprintf("a folder that is not the checkout was used to build the server: %+v", u))
		}
	})

	ginkgo.It("compares release versions to update the older side", func() {
		remote := Target{ID: "vps", Transport: "ssh"}
		// none is no update; otherwise which side updates, and whether the app
		// can't use the server meanwhile.
		type want struct{ none, updateApp, required bool }
		for _, c := range []struct {
			name, app, server string
			sameAPI           bool
			want              want
		}{
			{"server newer, same API", "0.5.0", "v0.6.0", true, want{updateApp: true}},
			{"server newer, other API", "0.5.0", "v0.6.0", false, want{updateApp: true, required: true}},
			{"app newer, same API", "0.5.0", "v0.4.2", true, want{}},
			{"app newer, other API", "0.5.0", "v0.4.2", false, want{required: true}},
			{"same release", "0.5.0", "v0.5.0", true, want{none: true}},
			{"same release, other API", "0.5.0", "v0.5.0", false, want{required: true}},
			// A development build on either side compares only the API.
			{"untagged server version", "0.5.0", "0.6.0", true, want{none: true}},
			{"development server metadata", "0.5.0", "v0.6.0+local", true, want{none: true}},
			{"development server, same API", "0.5.0", "v0.0.0-20261201-abcdef", true, want{none: true}},
			{"development server, other API", "0.5.0", "3f2a9c1", false, want{required: true}},
			{"development app, same API", "", "v0.6.0", true, want{none: true}},
			{"development app, other API", "", "v0.6.0", false, want{required: true}},
		} {
			hello := rpc.Hello{Version: c.server}
			if c.sameAPI {
				hello.Contract = serverContract
			}
			u := serverUpdate(remote, hello, c.app)
			if c.want.none {
				Expect(u).To(BeNil())
				continue
			}
			if u == nil || u.UpdateApp != c.want.updateApp || u.Required != c.want.required {
				ginkgo.Fail(fmt.Sprintf("%s: %+v, want %+v", c.name, u, c.want))
				continue
			}
			Expect(u.UpdateApp).To(Equal((u.ReleaseURL == "https://github.com/literallyJoel/stack-orchestrator/releases/tag/v0.6.0")))
		}
		// The server on this computer runs this app's own build, so it never
		// asks for the app to change.
		Expect(serverUpdate(thisComputer, rpc.Hello{Version: "v0.6.0", Contract: serverContract}, "0.5.0")).To(BeNil())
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

	ginkgo.It("uses the connected server’s profile for a remote update", func() {
		hello := rpc.Hello{AppDir: "/home/QA's test/$HOME", PID: 123}
		command := updateCommand(hello, `sh -c 'echo "$STACK_ORCHESTRATOR_DIR $STACK_ORCHESTRATOR_UPDATE_PID"'`)
		out, err := exec.Command("sh", "-c", command).Output()
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.TrimSpace(string(out))).To(Equal(hello.AppDir + " 123"))
	})

	ginkgo.It("reports each step of an update", func() {
		t := ginkgo.GinkgoTB()
		appDir := shortTempDir(t)
		t.Setenv("STACK_ORCHESTRATOR_DIR", appDir)
		stopServer(t, appDir)
		conn := newConn(appDir)
		startConnection(t, conn)
		var sent []ServerUpdateProgress
		service := &ConnectionService{c: conn, progress: func(p ServerUpdateProgress) { sent = append(sent, p) }}
		before, err := (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())

		last, err := service.UpdateServer()
		Expect(err).NotTo(HaveOccurred())
		states := func(p ServerUpdateProgress) string {
			var s []string
			for _, step := range p.Steps {
				s = append(s, step.State)
			}
			return strings.Join(s, " ")
		}
		var got []string
		for _, p := range sent {
			got = append(got, states(p))
		}
		got = append(got, states(last))
		want := []string{"running pending", "done running", "done done"}
		Expect(slices.Equal(got, want)).To(BeTrue())
		Expect(last.Server).To(Equal("this computer"))
		Expect(last.Steps[1].Detail).To(Equal("It runs " + conn.State().ServerVersion + "."))
		after, err := (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())
		Expect(after.StartedAt.After(before.StartedAt)).To(BeTrue())
	})
})
