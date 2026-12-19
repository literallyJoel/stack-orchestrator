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

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/pkg/shell"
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

	ginkgo.Context("restarts only the connected server’s systemd unit", func() {
		for _, tc := range []struct {
			pid, mainPID string
			restart      bool
		}{
			{"375", "375", true},
			{"375", "992", false},
			{"0", "0", false},
			{"", "375", false},
		} {
			ginkgo.It(tc.pid+"-unit-"+tc.mainPID, func(ctx ginkgo.SpecContext) {
				t := ginkgo.GinkgoTB()
				if runtime.GOOS != "linux" {
					ginkgo.Skip("systemd is used on Linux")
				}

				bin, calls := fakeInstall(t, t.TempDir())
				t.Setenv("STACK_ORCHESTRATOR_UPDATE_PID", tc.pid)
				t.Setenv("UNIT_PID", tc.mainPID)
				t.Setenv("CALLS", calls)
				const manager = `#!/bin/sh
case "$2" in
    show) echo "$UNIT_PID" ;;
    restart) echo restart >> "$CALLS" ;;
esac
`
				Expect(os.WriteFile(filepath.Join(bin, "systemctl"), []byte(manager), 0o700)).To(Succeed())
				h := host{run: hostWith(bin)}
				target := shell.Quote(filepath.Join(bin, "stack-orchestrator-server"))
				Expect(h.script(ctx, gzipped(t, fakeServer(calls)), "upload", target, fakeContract)).Error().NotTo(HaveOccurred())
				got, err := os.ReadFile(calls)
				Expect(err).NotTo(HaveOccurred())
				restarted := strings.Contains(string(got), "restart\n")
				stopped := strings.Contains(string(got), "new stop\n")
				Expect(restarted).To(Equal(tc.restart))
				Expect(stopped).NotTo(Equal(restarted))
			})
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

	ginkgo.It("updates release servers one step at a time", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		bin, calls := fakeInstall(t, t.TempDir())
		// The server's update command, after what a login shell prints.
		update := `#!/bin/sh
echo "$*" >> ` + calls + `
echo 'Welcome to the VPS'
case "$2" in
--check) printf 'running: v0.4.0\nlatest: v0.5.0\nrelease: https://example.com\njobs: 2\nv0.5.0 is available.\n' ;;
download) printf 'version: v0.5.0\nstaged: /srv/bin/.stack orchestrator.update-1\n' ;;
install) echo 'Jobs are running on the server.' >&2; exit 4 ;;
esac
`
		server := filepath.Join(bin, "stack-orchestrator-server")
		Expect(os.WriteFile(server, []byte(update), 0o700)).To(Succeed())
		run, exe := hostWith(bin), shell.Quote(server)

		check, err := CheckUpdate(ctx, run, exe)
		Expect(err).NotTo(HaveOccurred())
		Expect(check).To(Equal((UpdateCheck{Running: "v0.4.0", Jobs: 2})))
		staged, err := DownloadUpdate(ctx, run, exe, "0.5.0")
		Expect(err).NotTo(HaveOccurred())
		Expect(staged).To(Equal("/srv/bin/.stack orchestrator.update-1"))
		// The refusal keeps the server's message, and says why.
		if _, err := InstallUpdate(ctx, run, exe, staged); !errors.Is(err, ErrJobsRunning) || err.Error() != "Jobs are running on the server." {
			ginkgo.Fail(fmt.Sprintf("InstallUpdate while jobs run = %v", err))
		}
		if got, _ := os.ReadFile(calls); string(got) != "update --check\nupdate download --version 0.5.0\nupdate install /srv/bin/.stack orchestrator.update-1\n" {
			ginkgo.Fail(fmt.Sprintf("the server ran:\n%s", got))
		}
	})
})
