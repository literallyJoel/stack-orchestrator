package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type item struct {
	Name  string   `json:"name"`
	Count int      `json:"count"`
	Tags  []string `json:"tags"`
}

type testService struct{}

func (testService) Echo(name string, n int) (item, error) {
	return item{Name: name, Count: n, Tags: []string{"a"}}, nil
}
func (testService) Fail() error          { return errors.New("the stack is not running") }
func (testService) Nothing()             {}
func (testService) List() []string       { return []string{"x", "y"} }
func (s testService) Boom() (int, error) { panic("kaboom") }

func pair(t testing.TB, srv *Server, onEvent func(string, json.RawMessage)) *Client {
	t.Helper()
	a, b := net.Pipe()
	go srv.ServeConn(a)
	c, err := NewClient(context.Background(), b, onEvent)
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(c.Close)
	return c
}

func newTestServer() *Server {
	s := NewServer(func() Hello { return Hello{Protocol: Protocol, Host: "box", PID: 42} })
	s.Register("Test", testService{})
	return s
}

type waitingService struct{ started, cancelled chan struct{} }

func (s waitingService) Wait(ctx context.Context) {
	close(s.started)
	<-ctx.Done()
	close(s.cancelled)
}

type callerKey struct{}

type callerService struct{}

func (callerService) Who(ctx context.Context) string {
	caller, _ := ctx.Value(callerKey{}).(string)
	return caller
}

var _ = ginkgo.Describe("RPC server", func() {
	ginkgo.It("dispatches calls and returns results", func() {
		t := ginkgo.GinkgoTB()
		c := pair(t, newTestServer(), nil)
		ctx := context.Background()
		Expect(c.Hello().Host).To(Equal("box"))
		Expect(c.Hello().PID).To(BeNumerically("==", 42))

		var got item
		Expect(c.Call(ctx, "Test.Echo", &got, "web", 3)).To(Succeed())
		Expect(got.Name).To(Equal("web"))
		Expect(got.Count).To(BeNumerically("==", 3))
		Expect(got.Tags).To(HaveLen(1))

		var rpcErr *Error
		if err := c.Call(ctx, "Test.Fail", nil); !errors.As(err, &rpcErr) || err.Error() != "the stack is not running" {
			ginkgo.Fail(fmt.Sprintf("Fail = %v, want the service's own message", err))
		}
		Expect(c.Call(ctx, "Test.Nothing", nil)).To(Succeed())
		var list []string
		if err := c.Call(ctx, "Test.List", &list); err != nil || strings.Join(list, ",") != "x,y" {
			ginkgo.Fail(fmt.Sprintf("List = %v, %v", list, err))
		}
		if err := c.Call(ctx, "Test.Missing", nil); err == nil || !strings.Contains(err.Error(), "no method Test.Missing") {
			ginkgo.Fail(fmt.Sprintf("missing method = %v", err))
		}
		if err := c.Call(ctx, "Test.Echo", nil, "only one"); err == nil || !strings.Contains(err.Error(), "takes 2 arguments") {
			ginkgo.Fail(fmt.Sprintf("wrong arity = %v", err))
		}
		if err := c.Call(ctx, "Test.Echo", nil, 5, 3); err == nil || !strings.Contains(err.Error(), "argument 1") {
			ginkgo.Fail(fmt.Sprintf("wrong type = %v", err))
		}
		if err := c.Call(ctx, "Test.Boom", nil); err == nil || !strings.Contains(err.Error(), "kaboom") {
			ginkgo.Fail(fmt.Sprintf("panic = %v", err))
		}
		Expect(c.Call(ctx, "Test.Nothing", nil)).To(Succeed())
	})

	ginkgo.It("handles concurrent calls", func() {
		t := ginkgo.GinkgoTB()
		c := pair(t, newTestServer(), nil)
		errs := make(chan error, 50)
		for i := range 50 {
			go func() {
				var got item
				err := c.Call(context.Background(), "Test.Echo", &got, "n", i)
				if err == nil && got.Count != i {
					err = errors.New("answers were crossed")
				}
				errs <- err
			}()
		}
		for range 50 {
			Expect(<-errs).To(Succeed())
		}
	})

	ginkgo.It("delivers events in order", func() {
		t := ginkgo.GinkgoTB()
		srv := newTestServer()
		got := make(chan string, 10)
		pair(t, srv, func(name string, data json.RawMessage) {
			got <- name + ":" + string(data)
		})
		for i := range 3 {
			srv.Broadcast("tick", i)
		}
		for i := range 3 {
			var event string
			Eventually(got, 2*time.Second).Should(Receive(&event))
			Expect(event).To(Equal(fmt.Sprintf("tick:%d", i)))
		}
	})

	ginkgo.It("ignores output before the hello message", func() {
		a, b := net.Pipe()
		srv := newTestServer()
		go func() {
			_, _ = io.WriteString(a, "Welcome to the VPS\n{not json\n")
			srv.ServeConn(a)
		}()
		c, err := NewClient(context.Background(), b, nil)
		Expect(err).NotTo(HaveOccurred())
		defer c.Close()
		Expect(c.Call(context.Background(), "Test.Nothing", nil)).To(Succeed())
	})

	ginkgo.It("reports startup output on failure", func() {
		a, b := net.Pipe()
		go func() {
			_, _ = io.WriteString(a, "sh: stack-orchestrator-server: not found\n")
			_ = a.Close()
		}()
		_, err := NewClient(context.Background(), b, nil)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("not found"))
	})

	ginkgo.It("rejects protocol mismatches", func() {
		a, b := net.Pipe()
		srv := NewServer(func() Hello { return Hello{Protocol: Protocol + 1} })
		go srv.ServeConn(a)
		_, err := NewClient(context.Background(), b, nil)
		var pe *ProtocolError
		Expect(errors.As(err, &pe)).To(BeTrue())
	})

	ginkgo.It("fails calls when the server disappears", func() {
		a, b := net.Pipe()
		srv := newTestServer()
		go srv.ServeConn(a)
		c, err := NewClient(context.Background(), b, nil)
		Expect(err).NotTo(HaveOccurred())
		_ = a.Close()
		select {
		case <-c.Done():
		case <-time.After(2 * time.Second):
			ginkgo.Fail("client did not notice")
		}
		Expect(c.Call(context.Background(), "Test.Nothing", nil)).To(HaveOccurred(), "call on a closed connection worked")
	})

	ginkgo.It("times out when no hello arrives", func() {
		_, b := net.Pipe()
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		Expect(NewClient(ctx, b, nil)).Error().To(MatchError(context.DeadlineExceeded))
	})

	ginkgo.It("limits unterminated handshake preambles", func() {
		a, b := net.Pipe()
		defer func() { _ = a.Close() }()
		go func() { _, _ = io.WriteString(a, strings.Repeat("x", maxPreamble+4096)) }()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, err := NewClient(ctx, b, nil)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("not a Stack Orchestrator server"))
	})

	ginkgo.It("reports parse errors before closing", func() {
		a, b := net.Pipe()
		defer func() { _ = b.Close() }()
		Expect(b.SetDeadline(time.Now().Add(2 * time.Second))).To(Succeed())
		go newTestServer().ServeConn(a)
		dec := json.NewDecoder(b)
		var hello, reply message
		Expect(dec.Decode(&hello)).To(Succeed())
		Expect(io.WriteString(b, "{?")).Error().NotTo(HaveOccurred())
		if err := dec.Decode(&reply); err != nil || reply.Error == nil || reply.Error.Code != codeParse {
			ginkgo.Fail(fmt.Sprintf("terminal reply = %+v, %v", reply, err))
		}
	})

	ginkgo.It("releases only the cancelled request", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := newTestServer()
		waiter := waitingService{make(chan struct{}), make(chan struct{})}
		srv.Register("Long", waiter)
		c := pair(t, srv, nil)
		ctx, cancel := context.WithCancel(specCtx)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- c.Call(ctx, "Long.Wait", nil) }()
		select {
		case <-waiter.started:
		case <-time.After(time.Second * 3):
			ginkgo.Fail("request did not start")
		}
		cancel()
		Expect(<-done).To(MatchError(context.Canceled))
		select {
		case <-waiter.cancelled:
		case <-time.After(time.Second * 3):
			ginkgo.Fail("request stayed active on server")
		}
		Expect(c.Call(specCtx, "Test.Nothing", nil)).To(Succeed())
	})

	ginkgo.It("sets the caller identity on the connection context", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := NewServer(func() Hello { return Hello{Protocol: Protocol} })
		srv.Register("Caller", callerService{})
		srv.ConnContext = func(ctx context.Context, caller string) context.Context {
			if caller == "" {
				caller = "unnamed"
			}
			return context.WithValue(ctx, callerKey{}, caller)
		}
		c := pair(t, srv, nil)
		who := func() string {
			var got string
			Expect(c.Call(specCtx, "Caller.Who", &got)).To(Succeed())
			return got
		}
		Expect(who()).To(Equal("unnamed"))
		Expect(c.SetCaller("cli")).To(Succeed())
		Expect(who()).To(Equal("cli"))
	})

	ginkgo.It("forwards calls without local registration", func() {
		t := ginkgo.GinkgoTB()
		srv := newTestServer()
		before := srv.Describe()
		srv.Forward(func(_ context.Context, method string, args []json.RawMessage) (json.RawMessage, error) {
			if method == "plug.Fail" {
				return nil, &Error{Code: CodeNotRunning, Message: "plug is not running", Data: json.RawMessage(`{"plugin":"plug"}`)}
			}
			return args[0], nil
		})
		c := pair(t, srv, nil)

		var got string
		if err := c.Call(context.Background(), "plug.Echo", &got, "hi"); err != nil || got != "hi" {
			ginkgo.Fail(fmt.Sprintf("plug.Echo = %q, %v", got, err))
		}
		var rpcErr *Error
		if err := c.Call(context.Background(), "plug.Fail", nil); !errors.As(err, &rpcErr) || rpcErr.Code != CodeNotRunning || string(rpcErr.Data) != `{"plugin":"plug"}` {
			ginkgo.Fail(fmt.Sprintf("plug.Fail = %v", err))
		}
		Expect(srv.Describe()).To(Equal(before), "forwarded methods changed what the server describes, so its contract")
	})

	ginkgo.It("rejects duplicate method registrations", func() {
		srv := NewServer(nil)
		srv.Handle("jobs.start", func() {})
		defer func() {
			if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "jobs.start") {
				ginkgo.Fail(fmt.Sprintf("serving jobs.start twice panicked with %v, want a message naming it", r))
			}
		}()
		srv.Handle("jobs.start", func() {})
	})
})
