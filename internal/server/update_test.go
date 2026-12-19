package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/release"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/serverinstall/protocol"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// releaseBuild makes this test's server a release build of version.
func releaseBuild(t testing.TB, version string) {
	t.Helper()
	old := releaseVersion
	releaseVersion = version
	t.Cleanup(func() { releaseVersion = old })
}

// serverScript is a "server" that reports version.
func serverScript(version string) string {
	return "#!/bin/sh\n[ \"$1\" = version ] && echo " + version + "\nexit 0\n"
}

func checksumOf(archive []byte) string {
	sum := sha256.Sum256(archive)
	return hex.EncodeToString(sum[:])
}

// githubWith serves GitHub's latest release, v0.5.0, whose server archive for
// this platform holds script. sums gives the checksum the release lists for
// the archive.
func githubWith(t testing.TB, script string, sums func(archive []byte) string) release.Client {
	t.Helper()
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	Expect(tw.WriteHeader(&tar.Header{Name: Program, Mode: 0o755, Size: int64(len(script))})).To(Succeed())
	Expect(tw.Write([]byte(script))).Error().NotTo(HaveOccurred())
	Expect(errors.Join(tw.Close(), gz.Close())).To(Succeed())
	asset := Program + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+release.Repo+"/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"tag_name": "v0.5.0", "html_url": "https://example.test/v0.5.0"}`)
	})
	base := "/" + release.Repo + "/releases/download/v0.5.0/"
	mux.HandleFunc(base+asset, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive.Bytes()) })
	mux.HandleFunc(base+"SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, sums(archive.Bytes())+"  ./"+asset+"\n")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return release.Client{API: srv.URL, Web: srv.URL}
}

// updaterFor is an updater for a v0.4.0 server program in a new folder, with
// jobs running, whose restarts are counted.
func updaterFor(t testing.TB, client release.Client, jobs int) (u *updater, out, errs *strings.Builder, restarts *int) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), Program)
	Expect(os.WriteFile(exe, []byte(serverScript("v0.4.0")), 0o700)).To(Succeed())
	out, errs, restarts = &strings.Builder{}, &strings.Builder{}, new(int)
	u = &updater{
		exe: exe, client: client, stdout: out, stderr: errs,
		jobs:    func() (int, error) { return jobs, nil },
		restart: func() (string, error) { *restarts++; return "the test server", nil },
	}
	return u, out, errs, restarts
}

func program(t testing.TB, u *updater) string {
	t.Helper()
	data, err := os.ReadFile(u.exe)
	Expect(err).NotTo(HaveOccurred())
	return string(data)
}

// leftovers lists what is in the program's folder besides the program.
func leftovers(t testing.TB, u *updater) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(u.exe))
	Expect(err).NotTo(HaveOccurred())
	var names []string
	for _, e := range entries {
		if e.Name() != Program {
			names = append(names, e.Name())
		}
	}
	return names
}

// untouched checks that a refused update left the program, the running server
// and the folder as they were.
func untouched(t testing.TB, u *updater, restarts *int) {
	t.Helper()
	Expect(program(t, u)).To(Equal(serverScript("v0.4.0")))
	Expect(*restarts).To(BeNumerically("==", 0))
	Expect(leftovers(t, u)).To(BeEmpty())
}

var _ = ginkgo.Describe("Server updater", func() {
	ginkgo.It("replaces the executable with the latest release", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		u, out, errs, restarts := updaterFor(t, githubWith(t, serverScript("v0.5.0"), checksumOf), 0)

		Expect(u.run(nil)).To(BeNumerically("==", 0), "stderr: %s", errs)
		Expect(program(t, u)).To(Equal(serverScript("v0.5.0")))
		Expect(*restarts).To(BeNumerically("==", 1))
		Expect(leftovers(t, u)).To(BeEmpty())
		if info, err := os.Stat(u.exe); err != nil || info.Mode().Perm() != 0o755 {
			ginkgo.Fail(fmt.Sprintf("installed server: %v, %v", info, err))
		}
		for _, want := range []string{"version: v0.5.0\n", "installed: v0.5.0\nrestart: the test server\n"} {
			Expect(out.String()).To(ContainSubstring(want))
		}
	})

	ginkgo.It("leaves a current installation untouched", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.5.0")
		u, out, _, restarts := updaterFor(t, githubWith(t, serverScript("v0.5.0"), checksumOf), 0)
		if code := u.run(nil); code != 0 || !strings.Contains(out.String(), "up to date") {
			ginkgo.Fail(fmt.Sprintf("exit %d, output %q", code, out))
		}
		untouched(t, u, restarts)
	})

	ginkgo.It("requires a version for targeted updates", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		u, _, errs, restarts := updaterFor(t, githubWith(t, serverScript("v0.5.0"), checksumOf), 0)
		if code := u.run([]string{"--version", "soon"}); code != 1 || !strings.Contains(errs.String(), "not a version") {
			ginkgo.Fail(fmt.Sprintf("exit %d: %s", code, errs))
		}
		untouched(t, u, restarts)
	})

	ginkgo.It("refuses to update while jobs are running", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		u, _, errs, restarts := updaterFor(t, githubWith(t, serverScript("v0.5.0"), checksumOf), 2)
		if code := u.run(nil); code != protocol.ExitJobsRunning || !strings.Contains(errs.String(), "jobs are running") {
			ginkgo.Fail(fmt.Sprintf("exit %d: %s", code, errs))
		}
		untouched(t, u, restarts)
	})

	ginkgo.It("leaves development builds untouched", func() {
		t := ginkgo.GinkgoTB()
		u, out, errs, restarts := updaterFor(t, githubWith(t, serverScript("v0.5.0"), checksumOf), 0)
		staged := filepath.Join(t.TempDir(), "staged")
		for _, args := range [][]string{nil, {"download"}, {"install", staged}} {
			errs.Reset()
			if code := u.run(args); code != 1 || !strings.Contains(errs.String(), "development build") {
				ginkgo.Fail(fmt.Sprintf("update %v exited %d: %s", args, code, errs))
			}
		}
		untouched(t, u, restarts)
		// Checking still says which release is the latest.
		if code := u.run([]string{"--check"}); code != 0 || !strings.Contains(out.String(), "latest: v0.5.0\n") {
			ginkgo.Fail(fmt.Sprintf("check exited %d: %s", code, out))
		}
	})

	ginkgo.It("rejects archives with mismatched checksums", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		u, _, errs, restarts := updaterFor(t, githubWith(t, serverScript("v0.5.0"), func([]byte) string { return strings.Repeat("0", 64) }), 0)
		if code := u.run(nil); code != 1 || !strings.Contains(errs.String(), "checksum") {
			ginkgo.Fail(fmt.Sprintf("exit %d: %s", code, errs))
		}
		untouched(t, u, restarts)
	})

	ginkgo.It("keeps the previous binary if the new one fails to run", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		u, _, errs, restarts := updaterFor(t, release.Client{}, 0)
		staged := filepath.Join(filepath.Dir(u.exe), ".staged")
		Expect(os.WriteFile(staged, []byte("#!/bin/sh\nexit 1\n"), 0o700)).To(Succeed())
		if code := u.run([]string{"install", staged}); code != 1 || !strings.Contains(errs.String(), "does not run") {
			ginkgo.Fail(fmt.Sprintf("exit %d: %s", code, errs))
		}
		untouched(t, u, restarts)
	})

	ginkgo.It("serialises update steps", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		u, out, errs, restarts := updaterFor(t, githubWith(t, serverScript("v0.5.0"), checksumOf), 0)

		Expect(u.run([]string{"--check"})).To(BeNumerically("==", 0), "stderr: %s", errs)
		if report, err := protocol.ReadCheck(out.String()); err != nil || report.Running != "v0.4.0" || report.Jobs != 0 {
			ginkgo.Fail(fmt.Sprintf("update check: %+v, %v", report, err))
		}
		out.Reset()
		Expect(u.run([]string{"download", "--version", "0.5.0"})).To(BeNumerically("==", 0), "stderr: %s", errs)
		staged, err := protocol.ReadDownload(out.String())
		Expect(err).NotTo(HaveOccurred())
		out.Reset()
		Expect(filepath.Dir(staged)).To(Equal(filepath.Dir(u.exe)))
		Expect(program(t, u)).To(Equal(serverScript("v0.4.0")))
		Expect(*restarts).To(BeNumerically("==", 0))
		if code := u.run([]string{"install", staged}); code != 0 || program(t, u) != serverScript("v0.5.0") || *restarts != 1 {
			ginkgo.Fail(fmt.Sprintf("install exited %d (%s), %d restarts", code, errs, *restarts))
		}
		Expect(protocol.ReadRestart(out.String())).To(Equal("the test server"))
		Expect(leftovers(t, u)).To(BeEmpty())
	})

	ginkgo.It("reports whether an update is available", func() {
		t := ginkgo.GinkgoTB()
		client := githubWith(t, serverScript("v0.5.0"), checksumOf)
		for version, want := range map[string]string{"0.4.0": "v0.5.0 is available", "0.5.0": "up to date"} {
			releaseBuild(t, version)
			u, out, errs, _ := updaterFor(t, client, 3)
			Expect(u.run([]string{"--check"})).To(BeNumerically("==", 0), "stderr: %s", errs)
			for _, line := range []string{"running: v" + version + "\n", "latest: v0.5.0\n", "release: https://example.test/v0.5.0\n", "jobs: 3\n", want} {
				Expect(out.String()).To(ContainSubstring(line))
			}
		}
	})

	ginkgo.It("rejects extra arguments before making changes", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		client := githubWith(t, serverScript("v0.5.0"), checksumOf)
		for _, args := range [][]string{{"--check", "extra"}, {"--version", "0.5.0", "extra"}, {"download", "extra"}, {"install", "file", "extra"}} {
			u, _, _, restarts := updaterFor(t, client, 0)
			Expect(u.run(args)).To(BeNumerically("==", 2))
			untouched(t, u, restarts)
		}
	})

	ginkgo.It("limits self-updates to standalone servers", func() {
		Expect(Main("stack-orchestrator server", []string{"update", "--check"})).To(BeNumerically("==", 1))
	})

	// This spec updates a server over a connection that the restart cuts, as a
	// browser's is.
	ginkgo.It("notifies the browser of the installed version before restart", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		srv := New(t.TempDir(), nil)
		srv.updates.client = githubWith(t, serverScript("v0.5.0"), checksumOf)
		srv.program = filepath.Join(t.TempDir(), Program)
		Expect(os.WriteFile(srv.program, []byte(serverScript("v0.4.0")), 0o700)).To(Succeed())
		a, b := net.Pipe()
		srv.restartOnUpdate = func() (string, func()) { return "the test server", func() { _ = a.Close() } }
		go srv.RPC.ServeConn(a)
		c, err := rpc.NewClient(ctx, b, nil)
		Expect(err).NotTo(HaveOccurred())
		defer c.Close()

		var got ServerUpdated
		Expect(c.Call(ctx, "ServerService.Update", &got)).To(Succeed())
		Expect(got).To(Equal((ServerUpdated{Version: "v0.5.0", Restart: "the test server"})))
		if data, _ := os.ReadFile(srv.program); string(data) != serverScript("v0.5.0") {
			ginkgo.Fail(fmt.Sprintf("the program is %q", data))
		}
		select {
		case <-c.Done():
		case <-time.After(5 * time.Second):
			ginkgo.Fail("the server did not restart after answering")
		}
	})

	ginkgo.It("prevents browsers from updating the app’s own server", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		srv := New(t.TempDir(), nil)
		srv.restartOnUpdate = func() (string, func()) { ginkgo.Fail("the app's server restarted"); return "", nil }
		Expect((&ServerService{srv}).Update(ctx)).Error().To(MatchError(ContainSubstring("updates with the app")))
	})

	ginkgo.It("restarts the service only for its own process", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		var manager, response string
		switch runtime.GOOS {
		case "linux":
			manager, response = "systemctl", "1234"
		case "darwin":
			manager, response = "launchctl", "service = {\n\tpid = 1234\n}"
		default:
			ginkgo.Skip("no service manager")
		}
		script := "#!/bin/sh\necho '" + response + "'\n"
		Expect(os.WriteFile(filepath.Join(dir, manager), []byte(script), 0o700)).To(Succeed())
		t.Setenv("PATH", dir)
		if name, restart := runningService(123); restart != nil {
			ginkgo.Fail(fmt.Sprintf("detached process would restart %s", name))
		}
		if _, restart := runningService(1234); restart == nil {
			ginkgo.Fail("service would not be restarted")
		}
	})
})
