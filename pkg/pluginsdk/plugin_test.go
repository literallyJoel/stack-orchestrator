package pluginsdk

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Plugin SDK", func() {
	ginkgo.It("leaves the first event on the stream after handshake", func() {
		p := New("hello", "1.2.3")
		var request bytes.Buffer
		input := bufio.NewReader(strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{"settings":{"enabled":true}}}` + "\n" + `{"method":"event"}` + "\n"))
		reply, err := p.handshake(&request, input, "launch-token")
		Expect(err).NotTo(HaveOccurred())
		var req struct {
			JSONRPC string
			ID      int
			Method  string
			Params  struct{ Token, ID, Version, Protocol string }
		}
		Expect(json.Unmarshal(request.Bytes(), &req)).To(Succeed())
		Expect(req.JSONRPC).To(Equal("2.0"))
		Expect(req.ID).To(BeNumerically("==", 1))
		Expect(req.Method).To(Equal("$/handshake"))
		Expect(req.Params.Token).To(Equal("launch-token"))
		Expect(req.Params.ID).To(Equal("hello"))
		Expect(req.Params.Version).To(Equal("1.2.3"))
		Expect(req.Params.Protocol).NotTo(BeEmpty())
		Expect(string(reply.Settings)).To(Equal(`{"enabled":true}`))
		var msg struct{ Method string }
		if err := json.NewDecoder(input).Decode(&msg); err != nil || msg.Method != "event" {
			ginkgo.Fail(fmt.Sprintf("lost message after handshake: %+v, %v", msg, err))
		}
	})

	ginkgo.It("resolves the shared app directory", func() {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		dir := filepath.Join(app, "plugin-data", "hello")
		t.Setenv("STACK_ORCHESTRATOR_PLUGIN_DATA", dir)
		p := New("hello", "1.2.3")
		Expect(p.DataDir()).To(Equal(dir))
		Expect(p.AppDir()).To(Equal(app))
	})

	ginkgo.DescribeTable("shuts down background jobs", func(ctx ginkgo.SpecContext, disconnect bool) {
		srv := rpc.NewServer(nil)
		srv.Handle("jobs.start", func(title string) Job { return Job{ID: "42", Title: title} })
		a, b := net.Pipe()
		core := rpc.NewPeer(ctx, a, srv, nil)
		defer core.Close()
		p := New("hello", "1.2.3")
		stopped := make(chan error, 1)
		go func() { stopped <- p.serve(ctx, b) }()
		Eventually(core.Ready()).Should(BeClosed())

		done := make(chan struct{})
		_, err := p.RunJob(ctx, "build", func(jobCtx context.Context, _ func(string)) error {
			<-jobCtx.Done()
			close(done)
			return jobCtx.Err()
		})
		Expect(err).NotTo(HaveOccurred())
		if disconnect {
			core.Close()
			Eventually(stopped).Should(Receive(HaveOccurred()))
		} else {
			Expect(core.Call(ctx, "$/stop", nil)).To(Succeed())
			Eventually(stopped).Should(Receive(BeNil()))
		}
		Expect(done).To(BeClosed())
		Expect(p.Emit("changed", nil)).To(HaveOccurred())
	},
		ginkgo.Entry("on a normal stop", false),
		ginkgo.Entry("when the host disappears", true),
	)

	ginkgo.It("keeps a job alive beyond the request until cancellation", func(specCtx ginkgo.SpecContext) {
		srv := rpc.NewServer(nil)
		srv.Handle("jobs.start", func(title string) Job {
			return Job{ID: "42", Title: title, Status: "running"}
		})
		finished := make(chan [2]string, 1)
		srv.Handle("jobs.finish", func(id, reason string) Job {
			finished <- [2]string{id, reason}
			return Job{ID: id}
		})
		a, b := net.Pipe()
		core := rpc.NewPeer(specCtx, a, srv, nil)
		defer core.Close()
		p := New("hello", "1.2.3")
		plugin := rpc.NewPeer(specCtx, b, p.srv, p.onEvent)
		defer plugin.Close()
		p.Core.peer.Store(plugin)

		request, end := context.WithCancel(specCtx)
		defer end()
		running := make(chan context.Context, 1)
		job, err := p.RunJob(request, "build", func(ctx context.Context, _ func(string)) error {
			running <- ctx
			<-ctx.Done()
			return ctx.Err()
		})
		Expect(err).NotTo(HaveOccurred())
		end()
		select {
		case ctx := <-running:
			Expect(job.Title).To(Equal("build"))
			Expect(job.ID).To(Equal("42"))
			Expect(JobID(ctx)).To(Equal("42"))
			Expect(ctx.Err()).To(BeNil())
		case <-time.After(5 * time.Second):
			ginkgo.Fail("job did not start")
		}
		Expect(core.Send("jobs.cancel", map[string]string{"id": "42"})).To(Succeed())
		select {
		case result := <-finished:
			Expect(result).To(Equal([2]string{"42", context.Canceled.Error()}))
		case <-time.After(5 * time.Second):
			ginkgo.Fail("job did not end after cancellation")
		}
	})
})
