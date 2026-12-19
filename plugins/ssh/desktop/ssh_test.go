package main

import (
	"net"
	"os"
	"path/filepath"
	"slices"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("SSH transport", func() {
	ginkgo.It("makes local helpers available to SSH outside the launcher's PATH", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		bin, home := t.TempDir(), t.TempDir()
		t.Setenv("PATH", bin)
		t.Setenv("HOME", home)
		// OpenSSH can start helpers such as a ProxyCommand by name.
		helpers := filepath.Join(home, ".local", "bin")
		Expect(os.MkdirAll(helpers, 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(helpers, "test-ssh-proxy"), []byte("#!/bin/sh\necho connected\n"), 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\nexec test-ssh-proxy\n"), 0o700)).To(Succeed())

		tr := sshTransport{}
		settings := []byte(`{"host":"vps"}`)
		result, err := tr.Run(ctx, settings, "true", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.ExitCode).To(BeZero(), "%s", result.Stderr)
		Expect(result.Stdout).To(Equal("connected\n"))
	})

	ginkgo.It("uses a batch login shell except on an explicit connection", func() {
		t := ginkgo.GinkgoTB()
		// The transport describes the command to the app. No ssh daemon is needed.
		dir := t.TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\nexit 1\n"), 0700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		transport := sshTransport{askpass: "prompt-socket"}
		for _, tc := range []struct {
			raw           string
			interactive   bool
			batch, remote string
		}{
			{`{"host":"vps"}`, false, "BatchMode=yes", "sh -lc 'exec stack-orchestrator-server dial'"},
			{`{"host":"vps","command":"/opt/so/server"}`, true, "BatchMode=no", "sh -lc 'exec /opt/so/server dial'"},
		} {
			conn, err := transport.Connect([]byte(tc.raw), tc.interactive)
			Expect(err).NotTo(HaveOccurred())
			args := conn.Command
			Expect(len(args)).To(BeNumerically(">=", 4))
			Expect(slices.Equal(args[len(args)-3:], []string{"--", "vps", tc.remote})).To(BeTrue())
			Expect(args).To(ContainElement(tc.batch))
			Expect((conn.Env[askpassSocketEnv] == "prompt-socket")).To(Equal(tc.interactive))
		}
	})

	// A process that can set the environment of ssh could point its askpass at
	// another socket, so askpass answers only on the plugin's own.
	ginkgo.It("prevents askpass from connecting to another socket", func() {
		for name, socket := range map[string]struct{ dirPrefix, file string }{
			"another folder": {"other-", askpassName},
			"another name":   {askpassPrefix, "other"},
		} {
			dir, err := os.MkdirTemp(askpassDir, socket.dirPrefix)
			Expect(err).NotTo(HaveOccurred())
			ginkgo.DeferCleanup(func() { _ = os.RemoveAll(dir) })
			path := filepath.Join(dir, socket.file)
			listener, err := net.Listen("unix", path)
			Expect(err).NotTo(HaveOccurred())
			connected := make(chan bool, 1)
			go func() {
				conn, err := listener.Accept()
				if err == nil {
					_ = conn.Close()
				}
				connected <- err == nil
			}()

			Expect(runAskpass(path, []string{"Password:"})).To(BeNumerically("==", 1), "%s", name)
			_ = listener.Close()
			Expect(<-connected).To(BeFalse(), "%s", name)
		}
	})
})
