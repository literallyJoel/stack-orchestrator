package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/editor"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeTransport reaches a server on this computer as if it were another: it
// runs this test binary's dial, and every command it is given, here.
type fakeTransport struct {
	remoteDir string
	security  manifest.Transport
	// editors are the addresses it gives, by editor ID.
	editors map[string]string
}

func (f fakeTransport) Connect(ctx context.Context, _ json.RawMessage, _ bool, onEvent func(string, json.RawMessage)) (*rpc.Client, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "dial") // #nosec G204 -- This test binary.
	cmd.Env = append(os.Environ(), "STACK_ORCHESTRATOR_DIR="+f.remoteDir)
	return dialCommand(ctx, cmd, onEvent, func(msg string) string { return msg })
}

func (fakeTransport) Run(ctx context.Context, _ json.RawMessage, command string, stdin []byte) (desktopapi.RunResult, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command) // #nosec G204 -- The test's own commands.
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	r := desktopapi.RunResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		r.ExitCode, err = exit.ExitCode(), nil
	}
	return r, err
}

// TerminalCommand runs the command here, with VIA set to show it came this way.
func (fakeTransport) TerminalCommand(_ context.Context, _ json.RawMessage, command string) ([]string, error) {
	return []string{"env", "VIA=fake", "sh", "-c", command}, nil
}

func (f fakeTransport) EditorAddress(_ context.Context, _ json.RawMessage, id string) (string, error) {
	return f.editors[id], nil
}

func (fakeTransport) IsLocal(context.Context, json.RawMessage) (bool, error) { return false, nil }

func (f fakeTransport) Security() manifest.Transport { return f.security }

var secured = manifest.Transport{Encryption: "test", Authentication: "test"}

func (f fakeTransport) lookup(_ context.Context, id string) (transport, error) {
	if id != "fake" {
		return nil, errors.New("unexpected transport " + id)
	}
	return f, nil
}

// connectThrough saves a server reached through tr, as the transport "fake",
// connects to it and returns the connection.
func connectThrough(t testing.TB, tr fakeTransport) *Conn {
	t.Helper()
	conn := newConn(shortTempDir(t))
	conn.transport = tr.lookup
	service := &ConnectionService{c: conn}
	saved, err := service.SaveServer(Target{Transport: "fake", Label: "Fake VPS"})
	Expect(err).NotTo(HaveOccurred())
	Expect(service.UseServer(saved.ID)).To(Succeed())
	startConnection(t, conn)
	return conn
}

var _ = ginkgo.Describe("Desktop transports", func() {
	ginkgo.It("stops the child waiting for approval when a connection is cancelled", func(spec ginkgo.SpecContext) {
		reader, writer, err := os.Pipe()
		Expect(err).NotTo(HaveOccurred())
		defer reader.Close()
		defer writer.Close()
		// A transport wrapper runs SSH, which can be awaiting approval without
		// reading stdin. Its open descriptor tells us when it actually exits.
		cmd := exec.Command("sh", "-c", "(printf x >&3; exec sleep 10) & wait")
		cmd.ExtraFiles = []*os.File{writer}
		ctx, cancel := context.WithCancel(spec)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := dialCommand(ctx, cmd, nil, func(s string) string { return s })
			done <- err
		}()

		Expect(reader.SetReadDeadline(time.Now().Add(5 * time.Second))).To(Succeed())
		var ready [1]byte
		_, err = io.ReadFull(reader, ready[:])
		Expect(err).NotTo(HaveOccurred())
		cancel()
		Expect(<-done).To(MatchError(context.Canceled))
		Expect(writer.Close()).To(Succeed())
		_, err = reader.Read(ready[:])
		Expect(err).To(MatchError(io.EOF))
	})

	ginkgo.It("reach remote servers through their selected transport", func() {
		t := ginkgo.GinkgoTB()
		remoteDir := shortTempDir(t)
		stopServer(t, remoteDir)
		fake := fakeTransport{remoteDir: remoteDir, security: secured, editors: map[string]string{editor.Zed: "fake://vps"}}
		conn := connectThrough(t, fake)

		info, err := (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())
		Expect(info.AppDir).To(Equal(remoteDir))
		if st := conn.State(); st.Label != "Fake VPS" || st.Local {
			ginkgo.Fail(fmt.Sprintf("state = %+v", st))
		}
		// Its folders are the other computer's, so they are browsed on the server.
		Expect((&SettingsService{c: conn}).PickFolder()).Error().To(MatchError(ContainSubstring("file browser")))

		// Open in editor uses the address the transport gives the editor.
		args := filepath.Join(t.TempDir(), "args")
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "zed"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+args+"'\n"), 0o755); err != nil { // #nosec G306 -- A fake editor the test runs.
			ginkgo.Fail(fmt.Sprint(err))
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		service := &ConnectionService{c: conn}
		Expect(service.SetEditor(editor.Zed)).To(Succeed())
		Expect(service.Editor().Available).To(BeTrue(), "Open in editor is off for a transport that gives an address")
		workspace := shortTempDir(t)
		Expect((&SettingsService{c: conn}).SetWorkspaceRoot(workspace)).To(Succeed())
		Expect((&WorkspaceService{c: conn}).OpenInEditor(workspace)).To(Succeed())
		if got, err := os.ReadFile(args); err != nil || string(got) != "fake://vps"+workspace+"\n" {
			ginkgo.Fail(fmt.Sprintf("the editor was given %q, %v", got, err))
		}

		// A transport with no address for the editor turns Open in editor off.
		Expect(service.SetEditor(editor.VSCode)).To(Succeed())
		Expect(service.Editor().Available).To(BeFalse(), "Open in editor is on for a transport without an address")
		if err := (&WorkspaceService{c: conn}).OpenInEditor(workspace); err == nil || !strings.Contains(err.Error(), "can't open an editor") {
			ginkgo.Fail(fmt.Sprintf("Open in editor without an address = %v", err))
		}
	})

	ginkgo.It("reject transports without a security declaration", func() {
		t := ginkgo.GinkgoTB()
		conn := newConn(shortTempDir(t))
		conn.transport = fakeTransport{security: manifest.Transport{Encryption: "test"}}.lookup
		err := conn.Use(Target{ID: "vps", Transport: "fake"})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("does not say how it encrypts and authenticates"))
	})

	ginkgo.It("connects through a locally installed transport on the first attempt at startup", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		appDir := shortTempDir(t)
		plugins := testClientPlugins(appDir)
		plugintest.InstallBuilt(t, plugins.store, "faketransport", "testdata/transport")
		ginkgo.DeferCleanup(plugins.host.Stop)
		plugins.start(func() {})

		conn := newConn(appDir)
		conn.plugins = plugins
		if err := conn.Use(Target{ID: "gone", Transport: "missing"}); err == nil || !strings.Contains(err.Error(), "isn't running") {
			ginkgo.Fail(fmt.Sprintf("connecting through a plugin that isn't there = %v", err))
		}

		remoteDir := shortTempDir(t)
		stopServer(t, remoteDir)
		exe, err := os.Executable()
		Expect(err).NotTo(HaveOccurred())
		settings, err := json.Marshal(map[string]any{"dial": []string{exe, "dial"}, "env": map[string]string{"STACK_ORCHESTRATOR_DIR": remoteDir}})
		Expect(err).NotTo(HaveOccurred())
		Expect(conn.Use(Target{ID: "vps", Transport: "faketransport", Settings: settings})).To(Succeed())
		startConnection(t, conn)
		info, err := (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())
		Expect(info.AppDir).To(Equal(remoteDir))

		// The other calls reach the plugin with their arguments, and their
		// results come back.
		session, err := conn.current(specCtx)
		Expect(err).NotTo(HaveOccurred())
		tr, ctx := session.transport, specCtx
		Expect(tr.Run(ctx, settings, "uname", []byte("input"))).To(Equal((desktopapi.RunResult{ExitCode: 3, Stdout: "uname", Stderr: "input"})))
		if argv, err := tr.TerminalCommand(ctx, settings, "sign in"); err != nil || !slices.Equal(argv, []string{"echo", "sign in"}) {
			ginkgo.Fail(fmt.Sprintf("TerminalCommand = %q, %v", argv, err))
		}
		Expect(session.editorAddress(ctx, editor.Zed)).To(Equal("fake://vps"))
		Expect(session.editorAddress(ctx, editor.VSCode)).Error().To(HaveOccurred(), "VS Code has an address the plugin did not give")
	})
})
