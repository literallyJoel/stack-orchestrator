package serverinstall

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeServer is a server that records the commands it runs in calls, and
// reports the contract fakeContract.
func fakeServer(calls string) string {
	return "#!/bin/sh\necho \"new $*\" >> " + calls + "\n[ \"$1\" = version ] && echo v9.9.9\n[ \"$1\" = contract ] && echo " + fakeContract + "\nexit 0\n"
}

const fakeContract = "c0ffee"

// fakeRelease writes a release folder holding a server archive for this
// machine, whose server records the commands it runs in calls.
func fakeRelease(t testing.TB, dir, calls string) {
	t.Helper()
	server := fakeServer(calls)
	asset := "stack-orchestrator-server-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	f, err := os.Create(filepath.Join(dir, asset))
	Expect(err).NotTo(HaveOccurred())
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	Expect(tw.WriteHeader(&tar.Header{Name: "stack-orchestrator-server", Mode: 0o755, Size: int64(len(server))})).To(Succeed())
	Expect(tw.Write([]byte(server))).Error().NotTo(HaveOccurred())
	for _, c := range []interface{ Close() error }{tw, gz, f} {
		Expect(c.Close()).To(Succeed())
	}
	data, err := os.ReadFile(filepath.Join(dir, asset))
	Expect(err).NotTo(HaveOccurred())
	sum := sha256.Sum256(data)
	sums := "0000  ./other.zip\n" + hex.EncodeToString(sum[:]) + "  ./" + asset + "\n"
	Expect(os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0o600)).To(Succeed())
}

// fakeInstall writes an old server, running with no jobs, to a bin folder in
// dir, and returns the folder and the file that records the servers' calls.
func fakeInstall(t testing.TB, dir string) (string, string) {
	t.Helper()
	bin, calls := filepath.Join(dir, "bin"), filepath.Join(dir, "calls")
	Expect(os.Mkdir(bin, 0o700)).To(Succeed())
	old := "#!/bin/sh\necho \"old $*\" >> " + calls + "\n[ \"$1\" = status ] && echo 'Running: version v1, 1 clients, 0 running jobs, since now'\nexit 0\n"
	Expect(os.WriteFile(filepath.Join(bin, "stack-orchestrator-server"), []byte(old), 0o700)).To(Succeed())
	return bin, calls
}

// hostWith is a Runner that runs commands on this computer, as the host, with
// bin first on its PATH.
func hostWith(bin string) Runner {
	return func(ctx context.Context, command string, stdin []byte) (desktopapi.RunResult, error) {
		cmd := exec.CommandContext(ctx, "sh", "-c", command) // #nosec G204 -- The test runs the embedded script on its own temporary files.
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		cmd.Stdin = bytes.NewReader(stdin)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		r := desktopapi.RunResult{}
		err := cmd.Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			r.ExitCode = exit.ExitCode()
		} else if err != nil {
			return r, err
		}
		r.Stdout, r.Stderr = stdout.String(), stderr.String()
		return r, nil
	}
}

func gzipped(t testing.TB, program string) []byte {
	t.Helper()
	var upload bytes.Buffer
	gz := gzip.NewWriter(&upload)
	Expect(gz.Write([]byte(program))).Error().NotTo(HaveOccurred())
	Expect(gz.Close()).To(Succeed())
	return upload.Bytes()
}

var _ = ginkgo.Describe("Server installer", func() {
	ginkgo.It("ignores startup output from the login shell", func() {
		goos, goarch, err := parsePlatform("Welcome to the VPS\nplatform: linux arm64\n")
		Expect(err).NotTo(HaveOccurred())
		Expect(goos).To(Equal("linux"))
		Expect(goarch).To(Equal("arm64"))
		if _, _, err := parsePlatform("Welcome\n"); err == nil {
			ginkgo.Fail("output without a platform was accepted")
		}
	})

	ginkgo.It("installs a release and stops the old server", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		if _, err := exec.LookPath("curl"); err != nil {
			ginkgo.Skip("curl is needed to fetch the release")
		}
		dir := t.TempDir()
		bin, calls := fakeInstall(t, dir)
		release := filepath.Join(dir, "release")
		Expect(os.Mkdir(release, 0o700)).To(Succeed())
		fakeRelease(t, release, calls)
		h := host{run: hostWith(bin)}
		target := shell.Quote(filepath.Join(bin, "stack-orchestrator-server"))
		out, err := h.script(ctx, nil, "download", target, fakeContract, "file://"+release)
		Expect(err).NotTo(HaveOccurred())
		got, _ := os.ReadFile(calls)
		Expect(out).To(ContainSubstring("Installed v9.9.9"))
		Expect(string(got)).To(ContainSubstring("old status\nnew contract\nnew stop\nnew version\n"))

		Expect(os.WriteFile(filepath.Join(release, "SHA256SUMS"), []byte("bad  ./stack-orchestrator-server-"+runtime.GOOS+"-"+runtime.GOARCH+".tar.gz\n"), 0o600)).To(Succeed())
		Expect(h.script(ctx, nil, "download", target, fakeContract, "file://"+release)).Error().To(MatchError(ContainSubstring("does not match the release checksum")))
	})

	ginkgo.It("installs an uploaded server matching the app contract", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		bin, calls := fakeInstall(t, dir)
		h := host{run: hostWith(bin)}
		target := shell.Quote(filepath.Join(bin, "stack-orchestrator-server"))
		if goos, goarch, err := h.platform(ctx, target); err != nil || goos != runtime.GOOS || goarch != runtime.GOARCH {
			ginkgo.Fail(fmt.Sprintf("platform: %q %q %v", goos, goarch, err))
		}

		upload := gzipped(t, fakeServer(calls))
		// The script's refusal of another build's contract keeps its meaning.
		Expect(h.script(ctx, upload, "upload", target, "other")).Error().To(MatchError(ErrContractMismatch))
		if data, _ := os.ReadFile(filepath.Join(bin, "stack-orchestrator-server")); strings.Contains(string(data), "new") {
			ginkgo.Fail("the refused server was installed")
		}
		if out, err := h.script(ctx, upload, "upload", target, fakeContract); err != nil || !strings.Contains(out, "Installed v9.9.9") {
			ginkgo.Fail(fmt.Sprintf("upload = %q, %v", out, err))
		}
	})

	ginkgo.It("installs the server on a new host", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		_, calls := fakeInstall(t, dir)
		empty := t.TempDir()
		target := filepath.Join(dir, "fresh", "bin", "stack-orchestrator-server")
		upload := gzipped(t, fakeServer(calls))

		// An update has no server to replace, so it refuses.
		Expect((host{run: hostWith(empty)}).script(ctx, upload, "upload", shell.Quote(target), fakeContract)).Error().To(MatchError(ContainSubstring("Could not find")))
		h := host{run: hostWith(empty), newInstall: true}
		if _, _, err := h.platform(ctx, shell.Quote(target)); err != nil {
			ginkgo.Fail(fmt.Sprintf("platform of a new install = %v", err))
		}
		Expect(os.Stat(target)).Error().To(HaveOccurred(), "checking the platform installed the server")
		if _, err := h.script(ctx, upload, "upload", shell.Quote(target), fakeContract); err != nil {
			ginkgo.Fail(fmt.Sprintf("new install = %v", err))
		}
		if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o755 {
			ginkgo.Fail(fmt.Sprintf("installed server: %v, %v", info, err))
		}
	})

	ginkgo.It("requires a checkout for development builds", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		err := Install(ctx, hostWith(t.TempDir()), "x", desktopapi.ServerBuild{}, true)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("development build"))
	})
})
