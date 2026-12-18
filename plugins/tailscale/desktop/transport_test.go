package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Tailscale SSH", func() {
	ginkgo.BeforeEach(func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
		Expect(os.WriteFile(filepath.Join(dir, "tailscale"), []byte(`#!/bin/sh
if [ "$1" = ssh ]; then
  [ "$2" = user@100.65.1.3 ] || exit 255
  for command in "$@"; do :; done
  exec sh -c "$command"
fi
[ "$1 $2" = "status --json" ] || exit 1
echo '{"BackendState":"Running","Peer":{
 "one":{"ID":"test","DNSName":"test.example.ts.net.","Online":true,"TailscaleIPs":["100.65.1.3"],"sshHostKeys":["one"]},
 "two":{"ID":"gone","Expired":true,"TailscaleIPs":["100.65.1.4"],"sshHostKeys":["two"]},
 "three":{"ID":"no-ssh","TailscaleIPs":["100.65.1.5"]},
 "four":{"ID":"off-net","TailscaleIPs":["127.0.0.1"],"sshHostKeys":["four"]}
}}'
`), 0o700)).To(Succeed())
	})

	ginkgo.It("resolves eligible devices by stable ID for every operation", func(ctx ginkgo.SpecContext) {
		Expect(devices(ctx)).To(Equal([]device{{"test", "test.example.ts.net", true, "100.65.1.3"}}))
		s := target{Device: "test", User: "ubuntu"}
		argv, err := terminalCommand(ctx, s, "-V")
		Expect(err).NotTo(HaveOccurred())
		Expect(argv[1:]).To(Equal([]string{"ssh", "ubuntu@100.65.1.3", "-t", "--", "-V"}))
		for _, id := range []string{"gone", "no-ssh", "off-net", "100.65.1.3"} {
			s.Device = id
			Expect(connect(ctx, s, false)).Error().To(MatchError(ContainSubstring("no longer offers")))
		}
	})

	ginkgo.It("streams updater input and distinguishes remote exit codes from SSH failures", func(ctx ginkgo.SpecContext) {
		s := target{Device: "test", User: "user"}
		result, err := run(ctx, s, "cat; echo diagnostic >&2; exit 7", []byte("binary\x00input"))
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Stdout).To(Equal("binary\x00input"))
		Expect(result.Stderr).To(Equal("diagnostic\n"))
		Expect(result.ExitCode).To(Equal(7))
		s.User = "unreachable"
		Expect(run(ctx, s, "true", nil)).Error().To(MatchError(ContainSubstring("could not reach")))
	})

	ginkgo.It("preserves command diagnostics even when stderr contains long or partial lines", func(ctx ginkgo.SpecContext) {
		diagnostic := strings.Repeat("x", 128<<10) + "\r\nend"
		result, err := run(ctx, target{Device: "test", User: "user"}, "cat >&2; exit 7", []byte(diagnostic))
		Expect(err).NotTo(HaveOccurred())
		Expect(result.ExitCode).To(Equal(7))
		Expect(result.Stderr).To(Equal(diagnostic))
	})

	ginkgo.It("reports cancelled discovery without telling the user to reconnect Tailscale", func(spec ginkgo.SpecContext) {
		ctx, cancel := context.WithCancel(spec)
		cancel()
		Expect(devices(ctx)).Error().To(MatchError(context.Canceled))
	})

	ginkgo.It("cancels an updater command while the SSH proxy still holds its pipes", func(spec ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		ready := filepath.Join(t.TempDir(), "ready")
		t.Setenv("TEST_PROXY_READY", ready)
		ctx, cancel := context.WithCancel(spec)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := run(ctx, target{Device: "test", User: "user"}, `sleep 10 & touch "$TEST_PROXY_READY"; wait`, nil)
			done <- err
		}()
		Eventually(ready, 5*time.Second).Should(BeAnExistingFile())
		cancel()
		Eventually(done, 2*time.Second).Should(Receive(MatchError(context.Canceled)))
	})

	ginkgo.It("rejects options and relative paths before saving a server", func() {
		for _, s := range []target{
			{Device: "test", User: "-oProxyCommand=foo"},
			{Device: "test", User: "name@host"},
			{Device: "test", User: "user", Path: "server"},
			{Device: "test", User: "user", Path: "/server\nmore"},
		} {
			Expect(isLocal(s)).Error().To(HaveOccurred())
		}
	})

	ginkgo.It("opens only the Tailscale login page and keeps the challenge out of error messages", func() {
		const link = "https://login.tailscale.com/a/example"
		banner := func(url string) *strings.Reader {
			return strings.NewReader("# To authenticate, visit: " + url + "\n")
		}
		var output strings.Builder
		var opened []string
		open := func(url string) error { opened = append(opened, url); return nil }
		Expect(checkMessages(banner(link), &output, nil)).To(MatchError(ContainSubstring("choose Connect")))
		for _, bad := range []string{"http://login.tailscale.com/a/test", link + "/../other", "https://login.tailscale.com.evil.test/a/bad"} {
			Expect(checkMessages(banner(bad), &output, open)).To(HaveOccurred())
		}
		Expect(checkMessages(banner(link), &output, open)).To(Succeed())
		Expect(opened).To(Equal([]string{link}))
		Expect(output.String()).To(BeEmpty())
	})
})
