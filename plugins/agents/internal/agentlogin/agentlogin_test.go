package agentlogin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func script(t testing.TB, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agent")
	Expect(os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755)).To(Succeed())
	return p
}

func observedLogin(t testing.TB) (*Manager, func(func(Snapshot) bool) Snapshot) {
	t.Helper()
	events := make(chan Snapshot, 32)
	m := &Manager{Emit: func(s Snapshot) { events <- s }}
	t.Cleanup(m.Close)
	return m, func(matches func(Snapshot) bool) Snapshot {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case snapshot := <-events:
				if matches(snapshot) {
					return snapshot
				}
			case <-timer.C:
				ginkgo.Fail("timed out waiting for sign-in")
			}
		}
	}
}

var _ = ginkgo.Describe("Agent sign-in", func() {
	ginkgo.It("stops active sign-ins when the plugin shuts down", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		m, waitFor := observedLogin(t)
		spec := Spec{Agent: "codex", Binary: script(t, "echo 'Open https://auth.example.com/device'\nexec sleep 30\n")}
		Expect(m.Start(ctx, spec)).Error().NotTo(HaveOccurred())
		waitFor(func(s Snapshot) bool { return s.State == Waiting })
		m.Close()
		Expect(m.Start(ctx, spec)).Error().To(MatchError(context.Canceled))
	}, ginkgo.SpecTimeout(5*time.Second))

	ginkgo.It("reports the device link and code before completing", func() {
		t := ginkgo.GinkgoTB()
		bin := script(t, "echo 'Open https://auth.example.com/device'\necho 'Enter code: ABCD-EFGH'\necho done\n")
		m, waitFor := observedLogin(t)
		Expect(m.Start(context.Background(), Spec{Agent: "codex", Name: "Codex", Binary: bin})).Error().NotTo(HaveOccurred())
		done := waitFor(func(s Snapshot) bool { return s.State == Done })
		Expect(done.URL).To(Equal("https://auth.example.com/device"))
		Expect(done.Code).To(Equal("ABCD-EFGH"))
		Expect(done.Message).To(Equal(""))
	})

	ginkgo.It("requests and submits a pasted code", func() {
		t := ginkgo.GinkgoTB()
		bin := script(t, `echo 'visit: https://login.example.com/oauth?x=1'
printf 'Paste code here if prompted > '
read code
[ "$code" = the-code ]`)
		m, waitFor := observedLogin(t)
		Expect(m.Start(context.Background(), Spec{Agent: "claude", Name: "Claude Code", Binary: bin})).Error().NotTo(HaveOccurred())
		waitFor(func(s Snapshot) bool { return s.NeedsCode })
		Expect(m.Submit("claude", "  the-code  ")).To(Succeed())
		done := waitFor(func(s Snapshot) bool { return s.State == Done })
		Expect(done.NeedsCode).To(BeFalse(), "still asking for a code after it was sent")
	})

	ginkgo.It("stops sign-in on cancellation", func() {
		t := ginkgo.GinkgoTB()
		bin := script(t, "echo 'https://login.example.com/x'\nread answer\n")
		m, waitFor := observedLogin(t)
		Expect(m.Start(context.Background(), Spec{Agent: "opencode", Name: "OpenCode", Binary: bin})).Error().NotTo(HaveOccurred())
		waitFor(func(s Snapshot) bool { return s.URL != "" })
		m.Cancel("opencode")
		waitFor(func(s Snapshot) bool { return s.State == Cancelled })
		Expect(m.Submit("opencode", "code")).To(HaveOccurred(), "cancelled sign-in accepted a code")
	})

	ginkgo.It("refuses codes when no prompt is waiting", func() {
		m := &Manager{}
		Expect(m.Submit("claude", "x")).To(HaveOccurred(), "a code was accepted with no sign-in running")
	})

	ginkgo.It("publishes cancellation after a pending waiting event", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		entered := make(chan struct{})
		release := make(chan struct{})
		releaseWait := sync.OnceFunc(func() { close(release) })
		defer releaseWait()
		events := make(chan State, 4)
		m := &Manager{Emit: func(s Snapshot) {
			state := s.State
			if state == Waiting {
				close(entered)
				<-release
			}
			events <- state
		}}
		bin := script(t, "echo 'https://login.example.com'\nread answer\n")
		Expect(m.Start(ctx, Spec{Agent: "agent", Binary: bin})).Error().NotTo(HaveOccurred())
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			ginkgo.Fail("sign-in never reached the approval page")
		}
		cancelled := make(chan struct{})
		go func() {
			m.Cancel("agent")
			close(cancelled)
		}()
		select {
		case <-cancelled:
		case <-time.After(5 * time.Second):
			ginkgo.Fail("a busy UI blocked cancellation")
		}
		releaseWait()
		for _, want := range []State{Starting, Waiting, Cancelled} {
			select {
			case got := <-events:
				Expect(got).To(Equal(want))
			case <-time.After(5 * time.Second):
				ginkgo.Fail(fmt.Sprintf("missing event %v", want))
			}
		}
	})

	ginkgo.It("interrupts a blocked code submission", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		bin := script(t, "echo 'Paste the code'\n/bin/dd bs=1 count=1 of=/dev/null 2>/dev/null\necho 'https://login.example.com/received'\nexec /bin/sleep 30\n")
		m, waitFor := observedLogin(t)
		Expect(m.Start(ctx, Spec{Agent: "agent", Binary: bin})).Error().NotTo(HaveOccurred())
		waitFor(func(s Snapshot) bool { return s.NeedsCode })
		submitted := make(chan error, 1)
		go func() { submitted <- m.Submit("agent", strings.Repeat("x", 4<<20)) }()
		waitFor(func(s Snapshot) bool { return s.URL != "" })
		m.Cancel("agent")
		select {
		case err := <-submitted:
			Expect(err).To(HaveOccurred(), "the command accepted a code it never finished reading")
		case <-time.After(5 * time.Second):
			ginkgo.Fail("cancellation did not interrupt the blocked write")
		}
		waitFor(func(s Snapshot) bool { return s.State == Cancelled })
	})
})
