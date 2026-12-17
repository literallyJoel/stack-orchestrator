package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// askService answers by calling back the side that asked, as a plugin does
// when it uses the core API while serving a call.
type askService struct{ peer **Peer }

func (s askService) Ask(ctx context.Context, name string) (string, error) {
	var got item
	if err := (*s.peer).Call(ctx, "Test.Echo", &got, name, 1); err != nil {
		return "", err
	}
	return "asked " + got.Name, nil
}

// peers connects two peers, each serving Test, Long and Ask, and returns the
// waiting service each one serves.
func peers(t testing.TB, onEvent func(side, name string, data json.RawMessage)) (core, plugin *Peer, coreWaits, pluginWaits waitingService) {
	t.Helper()
	a, b := net.Pipe()
	serve := func(side string, rw net.Conn, self **Peer) waitingService {
		srv := newTestServer()
		waits := waitingService{make(chan struct{}), make(chan struct{})}
		srv.Register("Long", waits)
		srv.Register("Ask", askService{self})
		*self = NewPeer(t.Context(), rw, srv, func(name string, data json.RawMessage) {
			if onEvent != nil {
				onEvent(side, name, data)
			}
		})
		t.Cleanup((*self).Close)
		return waits
	}
	coreWaits = serve("core", a, &core)
	pluginWaits = serve("plugin", b, &plugin)
	return core, plugin, coreWaits, pluginWaits
}

type notRunningService struct{}

// Status fails as a forwarded call does: with the other side's *Error, wrapped.
func (notRunningService) Status() error {
	err := &Error{Code: CodeNotRunning, Message: "T3 is not running", Data: json.RawMessage(`{"plugin":"t3","state":"crashed"}`)}
	return fmt.Errorf("t3.Status: %w", err)
}

var _ = ginkgo.Describe("Bidirectional RPC", func() {
	ginkgo.It("handles simultaneous calls in both directions", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		core, plugin, _, _ := peers(t, nil)
		errs := make(chan error, 80)
		for i := range 20 {
			for side, p := range map[string]*Peer{"core": core, "plugin": plugin} {
				go func() {
					var got item
					err := p.Call(ctx, "Test.Echo", &got, side, i)
					if err == nil && (got.Name != side || got.Count != i) {
						err = fmt.Errorf("%s asked for %d and got %+v", side, i, got)
					}
					errs <- err
				}()
				go func() {
					var got string
					err := p.Call(ctx, "Ask.Ask", &got, side)
					if err == nil && got != "asked "+side {
						err = fmt.Errorf("%s's call back answered %q", side, got)
					}
					errs <- err
				}()
			}
		}
		for range 80 {
			Expect(<-errs).To(Succeed())
		}
	})

	ginkgo.Context("cancels requests in either direction", func() {
		for _, direction := range []string{"core to plugin", "plugin to core"} {
			ginkgo.It(direction, func(specCtx ginkgo.SpecContext) {
				t := ginkgo.GinkgoTB()
				core, plugin, coreWaits, pluginWaits := peers(t, nil)
				caller, callee := core, pluginWaits
				if direction == "plugin to core" {
					caller, callee = plugin, coreWaits
				}

				ctx, cancel := context.WithCancel(specCtx)
				defer cancel()
				done := make(chan error, 1)
				go func() { done <- caller.Call(ctx, "Long.Wait", nil) }()
				select {
				case <-callee.started:
				case <-time.After(3 * time.Second):
					ginkgo.Fail("request did not start")
				}
				cancel()
				Expect(<-done).To(MatchError(context.Canceled))
				select {
				case <-callee.cancelled:
				case <-time.After(3 * time.Second):
					ginkgo.Fail("the other side kept running the request")
				}
				Expect(caller.Call(specCtx, "Test.Nothing", nil)).To(Succeed())
			})
		}
	})

	ginkgo.It("delivers events in order in both directions", func() {
		t := ginkgo.GinkgoTB()
		type received struct{ side, event string }
		events := make(chan received, 10)
		core, plugin, _, _ := peers(t, func(side, name string, data json.RawMessage) {
			events <- received{side, name + ":" + string(data)}
		})
		for i := range 3 {
			Expect(core.Send("settings.changed", i)).To(Succeed())
			Expect(plugin.Send("t3.signin", i)).To(Succeed())
		}
		got := map[string][]string{}
		for range 6 {
			select {
			case ev := <-events:
				got[ev.side] = append(got[ev.side], ev.event)
			case <-time.After(2 * time.Second):
				ginkgo.Fail("event did not arrive")
			}
		}
		if s := strings.Join(got["plugin"], " "); s != "settings.changed:0 settings.changed:1 settings.changed:2" {
			ginkgo.Fail(fmt.Sprintf("plugin got %s", s))
		}
		if s := strings.Join(got["core"], " "); s != "t3.signin:0 t3.signin:1 t3.signin:2" {
			ginkgo.Fail(fmt.Sprintf("core got %s", s))
		}
	})

	ginkgo.It("fails an in-flight call when the stream closes", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		core, plugin, _, pluginWaits := peers(t, nil)
		done := make(chan error, 1)
		go func() { done <- core.Call(ctx, "Long.Wait", nil) }()
		select {
		case <-pluginWaits.started:
		case <-time.After(3 * time.Second):
			ginkgo.Fail("request did not start")
		}
		plugin.Close()
		select {
		case err := <-done:
			Expect(err).To(HaveOccurred())
			Expect(err).NotTo(MatchError(context.Canceled))
		case <-time.After(3 * time.Second):
			ginkgo.Fail("call did not fail")
		}
		select {
		case <-pluginWaits.cancelled:
		case <-time.After(3 * time.Second):
			ginkgo.Fail("the request kept running after its stream closed")
		}
		<-core.Done()
		Expect(core.Err()).NotTo(BeNil(), "Err is nil after the stream closed")
	})

	ginkgo.It("preserves error codes and data", func(ctx ginkgo.SpecContext) {
		a, b := net.Pipe()
		srv := NewServer(nil)
		srv.Register("t3", notRunningService{})
		plugin := NewPeer(ctx, a, srv, nil)
		core := NewPeer(ctx, b, NewServer(nil), nil)
		ginkgo.DeferCleanup(plugin.Close)
		ginkgo.DeferCleanup(core.Close)

		var rpcErr *Error
		err := core.Call(ctx, "t3.Status", nil)
		Expect(errors.As(err, &rpcErr)).To(BeTrue())
		Expect(rpcErr.Code).To(Equal(CodeNotRunning))
		Expect(rpcErr.Message).To(Equal("t3.Status: T3 is not running"))
		Expect(string(rpcErr.Data)).To(Equal(`{"plugin":"t3","state":"crashed"}`))
	})

	ginkgo.It("waits for the other peer’s ready signal", func(ctx ginkgo.SpecContext) {
		a, b := net.Pipe()
		core := NewPeer(ctx, a, newTestServer(), nil)
		ginkgo.DeferCleanup(core.Close)
		ginkgo.DeferCleanup(func() { _ = b.Close() })
		select {
		case <-core.Ready():
			ginkgo.Fail("ready before $/ready")
		default:
		}
		Expect(fmt.Fprintln(b, `{"jsonrpc":"2.0","method":"$/ready"}`)).Error().NotTo(HaveOccurred())
		select {
		case <-core.Ready():
		case <-time.After(2 * time.Second):
			ginkgo.Fail("not ready after $/ready")
		}
	})

	ginkgo.It("runs handlers in the peer context and permits replies through events", func(specCtx ginkgo.SpecContext) {
		a, b := net.Pipe()
		srv := NewServer(nil)
		srv.Register("Caller", callerService{})
		srv.Handle("caller.tell", func(ctx context.Context) error {
			return PeerFrom(ctx).Send("told", "only the caller")
		})
		core := NewPeer(context.WithValue(specCtx, callerKey{}, "plugin:t3"), a, srv, nil)
		events := make(chan string, 1)
		plugin := NewPeer(specCtx, b, NewServer(nil), func(name string, data json.RawMessage) { events <- name })
		ginkgo.DeferCleanup(core.Close)
		ginkgo.DeferCleanup(plugin.Close)

		var got string
		if err := plugin.Call(specCtx, "Caller.Who", &got); err != nil || got != "plugin:t3" {
			ginkgo.Fail(fmt.Sprintf("caller = %q, %v", got, err))
		}
		Expect(plugin.Call(specCtx, "caller.tell", nil)).To(Succeed())
		select {
		case name := <-events:
			Expect(name).To(Equal("told"))
		case <-time.After(2 * time.Second):
			ginkgo.Fail("the event did not reach the side that called")
		}
	})
})
