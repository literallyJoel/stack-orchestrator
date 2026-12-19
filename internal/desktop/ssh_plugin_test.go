package desktop

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/editor"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/secret"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// These tests reach servers through the ssh plugin, running as it does in the
// app, with an ssh on PATH that runs the remote command here.

// The fake ssh programs' bodies. runRemote is what a connected ssh does with
// the command it was given.
const (
	runRemote = "for last; do :; done\nexec /bin/sh -c \"$last\"\n"
	// greeting is printed by a login shell before the server's hello.
	greeting = "echo 'Welcome to the VPS'\n" + runRemote
	// protectedHost asks for the host's key, then for the key's passphrase, as
	// ssh does. SSH_ASKPASS_PROMPT is cleared, so each is a question to answer.
	protectedHost = `unset SSH_ASKPASS_PROMPT
trusted=$("$SSH_ASKPASS" 'Are you sure you want to continue connecting (yes/no/[fingerprint])?') || exit 1
test "$trusted" = yes || exit 1
key=$("$SSH_ASKPASS" 'Enter passphrase for key "test-key":') || exit 1
test "$key" = "test passphrase" || exit 1
unset STACK_ORCHESTRATOR_ASKPASS_SOCKET
` + runRemote
)

// fakeSSH puts an ssh that runs body on PATH, with stand-ins for the system
// keychain tools the server it reaches uses.
func fakeSSH(t testing.TB, body string) string {
	t.Helper()
	bin := t.TempDir()
	for name, script := range map[string]string{
		"ssh":         "#!/bin/sh\n" + body,
		"security":    "#!/bin/sh\nprintf 'server-test-token\\n'\n",
		"secret-tool": "#!/bin/sh\nprintf 'server-test-token\\n'\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil { // #nosec G306 -- Fake programs the test runs.
			ginkgo.Fail(fmt.Sprint(err))
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return filepath.Join(bin, "ssh")
}

// sshServer is a server reached with the ssh plugin.
func sshServer(label, host, command string) Target {
	settings, err := json.Marshal(map[string]string{"host": host, "command": command})
	if err != nil {
		panic(err)
	}
	return Target{Transport: "ssh", Label: cmp.Or(label, host), Settings: settings}
}

// withSSHPlugin installs and starts the ssh plugin, built from this
// repository, and returns the connection that uses it and the plugin's
// transport. The plugin asks its questions through prompts.
func withSSHPlugin(t testing.TB, prompts *desktopapi.Prompts) (*Conn, transport) {
	t.Helper()
	appDir := shortTempDir(t)
	plugins := newClientPlugins(appDir, func(string, any) {}, prompts, desktopActions{})
	plugintest.InstallBuilt(t, plugins.store, "ssh", "../../plugins/ssh")
	t.Cleanup(plugins.host.Stop)
	plugins.start(func() {})

	conn := newConn(appDir)
	conn.plugins = plugins
	tr, err := plugins.transport(t.Context(), "ssh")
	Expect(err).NotTo(HaveOccurred())
	return conn, tr
}

// remoteServer starts the command that runs a server in its own folder, as
// the server's host would, and returns it with the folder.
func remoteServer(t testing.TB) (command, dir string) {
	t.Helper()
	dir = shortTempDir(t)
	stopServer(t, dir)
	exe, err := os.Executable()
	Expect(err).NotTo(HaveOccurred())
	return "env " + shell.Quote("PATH="+os.Getenv("PATH")) + " " + shell.Quote("STACK_ORCHESTRATOR_DIR="+dir) + " " + shell.Quote(exe), dir
}

// answers is the user: it answers every prompt with the reply for its kind,
// or cancels it when there is none, and keeps what it was asked.
type answers struct {
	prompts *desktopapi.Prompts
	mu      sync.Mutex
	asked   []desktopapi.Pending
}

func newAnswers(reply map[string]string) *answers {
	a := &answers{}
	a.prompts = desktopapi.NewPrompts(func(pending []desktopapi.Pending) {
		for _, p := range pending {
			// The list holds each prompt until it ends.
			a.mu.Lock()
			seen := slices.ContainsFunc(a.asked, func(x desktopapi.Pending) bool { return x.ID == p.ID })
			if !seen {
				a.asked = append(a.asked, p)
			}
			a.mu.Unlock()
			if seen {
				continue
			}
			go func() {
				if answer, ok := reply[p.Kind]; ok {
					_ = a.prompts.Answer(p.ID, secret.New(answer))
				} else {
					_ = a.prompts.Cancel(p.ID)
				}
			}()
		}
	})
	return a
}

var _ = ginkgo.Describe("Desktop SSH plugin", func() {
	ginkgo.It("connects to a server over SSH", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		fakeSSH(t, "test-ssh-proxy || exit 255\n"+greeting)
		command, remoteDir := remoteServer(t)
		conn, _ := withSSHPlugin(t, desktopapi.NewPrompts(nil))
		stopServer(t, conn.appDir)

		// The desktop starts the dial command. Only its tool PATH has this helper.
		home := t.TempDir()
		t.Setenv("HOME", home)
		helpers := filepath.Join(home, ".local", "bin")
		Expect(os.MkdirAll(helpers, 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(helpers, "test-ssh-proxy"), []byte("#!/bin/sh\nexit 0\n"), 0o700)).To(Succeed())

		Expect(conn.Use(sshServer("", "you@vps", command))).To(Succeed())
		startConnection(t, conn)
		info, err := (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())
		Expect(info.AppDir).To(Equal(remoteDir))
		if st := conn.State(); st.Label != "you@vps" || st.Local {
			ginkgo.Fail(fmt.Sprintf("state = %+v", st))
		}
		listing, err := (&FilesService{c: conn}).List(remoteDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(listing.Path).To(Equal(remoteDir))

		oldSession, err := conn.current(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(conn.Use(thisComputer)).To(Succeed())
		Expect((&ServerService{oldSession}).Info()).Error().To(HaveOccurred(), "an action bound to the previous SSH server survived a switch")
		info, err = (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())
		Expect(info.AppDir).To(Equal(conn.appDir))
	})

	ginkgo.It("explains how to recover from a failed connection", func() {
		t := ginkgo.GinkgoTB()
		fakeSSH(t, greeting)
		conn, _ := withSSHPlugin(t, desktopapi.NewPrompts(nil))
		err := conn.Use(sshServer("", "vps", "/no/such/stack-orchestrator-server"))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("full path"))
		if s := loadClientSettings(conn.appDir); !s.Server.isThisComputer() {
			ginkgo.Fail(fmt.Sprintf("a failed switch was saved: %+v", s.Server))
		}
	})

	ginkgo.It("prompts for host key confirmation and passphrase", func() {
		t := ginkgo.GinkgoTB()
		fakeSSH(t, protectedHost)
		command, remoteDir := remoteServer(t)
		user := newAnswers(map[string]string{desktopapi.HostKey: "yes", desktopapi.Secret: "test passphrase"})
		conn, _ := withSSHPlugin(t, user.prompts)
		service := &ConnectionService{c: conn}

		dev, err := service.SaveServer(sshServer("Dev", "dev", ""))
		Expect(err).NotTo(HaveOccurred())
		staging, err := service.SaveServer(sshServer("Staging", "staging", command))
		Expect(err).NotTo(HaveOccurred())
		Expect(service.UseServer(staging.ID)).To(Succeed())
		startConnection(t, conn)
		info, err := (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())
		Expect(info.AppDir).To(Equal(remoteDir))

		user.mu.Lock()
		defer user.mu.Unlock()
		Expect(len(user.asked)).To(BeNumerically(">=", 2))
		Expect(user.asked[0].Kind).To(Equal(desktopapi.HostKey))
		Expect(user.asked[1].Kind).To(Equal(desktopapi.Secret))
		Expect(user.asked[1].Message).To(ContainSubstring("passphrase"))
		Expect(user.asked[0].Plugin).To(Equal("SSH"))
		Expect(service.DeleteServer(dev.ID)).To(Succeed())
		raw, err := os.ReadFile(clientSettingsPath(conn.appDir))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).NotTo(ContainSubstring("test passphrase"))
	})

	ginkgo.It("cancels the connection when a prompt is dismissed", func() {
		t := ginkgo.GinkgoTB()
		// A question that only failed would have ssh carry on with other ways to
		// sign in, as this one does.
		fakeSSH(t, `unset SSH_ASKPASS_PROMPT
"$SSH_ASKPASS" 'Are you sure you want to continue connecting (yes/no/[fingerprint])?' >/dev/null
echo 'ssh carried on' >&2
`)
		user := newAnswers(nil)
		conn, _ := withSSHPlugin(t, user.prompts)

		err := conn.Use(sshServer("", "vps", ""))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(Equal("Connecting was cancelled"))
		user.mu.Lock()
		defer user.mu.Unlock()
		if kinds := user.asked; len(kinds) != 1 || kinds[0].Kind != desktopapi.HostKey {
			ginkgo.Fail(fmt.Sprintf("ssh asked %+v after the first prompt was cancelled", kinds))
		}
	})

	ginkgo.It("runs commands and supplies terminal and editor addresses", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		ssh := fakeSSH(t, runRemote)
		_, tr := withSSHPlugin(t, desktopapi.NewPrompts(nil))
		settings := sshServer("", "you@vps", "").Settings

		r, err := tr.Run(ctx, settings, "cat; echo out; echo err >&2; exit 3", []byte("in\n"))
		if want := (desktopapi.RunResult{ExitCode: 3, Stdout: "in\nout\n", Stderr: "err\n"}); err != nil || r != want {
			ginkgo.Fail(fmt.Sprintf("Run = %+v, %v; want %+v", r, err, want))
		}
		argv, err := tr.TerminalCommand(ctx, settings, "sign in")
		if want := []string{ssh, "-t", "--", "you@vps", "sign in"}; err != nil || !slices.Equal(argv, want) {
			ginkgo.Fail(fmt.Sprintf("TerminalCommand = %q, %v; want %q", argv, err, want))
		}
		for id, want := range map[string]string{editor.VSCode: "ssh-remote+you@vps", editor.Zed: "ssh://you@vps", "other": ""} {
			Expect(tr.EditorAddress(ctx, settings, id)).To(Equal(want))
		}
		if local, err := tr.IsLocal(ctx, settings); err != nil || local {
			ginkgo.Fail(fmt.Sprintf("IsLocal = %v, %v", local, err))
		}
	})

	ginkgo.It("reports failure to execute a remote command", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		fakeSSH(t, "echo 'Permission denied (publickey).' >&2\nexit 255\n")
		_, tr := withSSHPlugin(t, desktopapi.NewPrompts(nil))
		_, err := tr.Run(ctx, sshServer("", "vps", "").Settings, "true", nil)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("Permission denied (publickey). Connect from the server picker"))
	})

	ginkgo.It("refuses to save unusable server settings", func() {
		t := ginkgo.GinkgoTB()
		conn, _ := withSSHPlugin(t, desktopapi.NewPrompts(nil))
		service := &ConnectionService{c: conn}
		for _, host := range []string{"", "-oProxyCommand=evil", "two words", "a'b"} {
			Expect(service.SaveServer(sshServer("", host, ""))).Error().To(HaveOccurred(), "host %q was saved", host)
		}
		Expect(service.SaveServer(sshServer("", "you@vps.example.com", ""))).Error().NotTo(HaveOccurred())
	})
})
