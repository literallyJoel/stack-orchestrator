package coreapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// core is the core API over a jobs manager and a plugin store, recording the pages it opens.
type core struct {
	jobs     *jobs.Manager
	plugins  *store.Store
	settings *settings.Store
	opened   []string
	// workspace is the workspace folder the overlays are kept in, and emitted
	// the events the core sent to the apps.
	workspace string
	emitted   []rpcEvent
	srv       *rpc.Server
}

func newCore(t testing.TB) *core {
	t.Helper()
	appDir := t.TempDir()
	plugins := store.Open(appDir)
	c := &core{jobs: jobs.NewManager(nil), plugins: plugins, settings: settings.Open(appDir, plugins, settings.Server), workspace: t.TempDir(), srv: rpc.NewServer(nil)}
	New(c.jobs, c.settings, func() (string, error) { return c.workspace, nil }, func(url string) error {
		c.opened = append(c.opened, url)
		return nil
	}, func(name string, data any) {
		b, _ := json.Marshal(data)
		c.emitted = append(c.emitted, rpcEvent{name, string(b)})
	}).Register(c.srv)
	return c
}

// plugin connects a plugin to the core as the supervisor does, and returns
// its end of the stream and the events it receives.
func (c *core) plugin(t testing.TB, id string) (*rpc.Peer, <-chan rpcEvent) {
	t.Helper()
	a, b := net.Pipe()
	coreSide := rpc.NewPeer(identity.WithCaller(context.Background(), identity.Plugin(id)), a, c.srv, nil)
	events := make(chan rpcEvent, 10)
	p := rpc.NewPeer(context.Background(), b, rpc.NewServer(nil), func(name string, data json.RawMessage) {
		events <- rpcEvent{name, string(data)}
	})
	t.Cleanup(coreSide.Close)
	t.Cleanup(p.Close)
	return p, events
}

type rpcEvent struct{ name, data string }

func next(t testing.TB, received <-chan rpcEvent) rpcEvent {
	t.Helper()
	select {
	case e := <-received:
		return e
	case <-time.After(5 * time.Second):
		ginkgo.Fail("no event arrived")
	}
	return rpcEvent{}
}

// JSON object member order is irrelevant on the wire.
func wantEvent(t testing.TB, ev rpcEvent, name, data string) {
	t.Helper()
	var got, want any
	Expect(json.Unmarshal([]byte(ev.data), &got)).To(Succeed())
	Expect(json.Unmarshal([]byte(data), &want)).To(Succeed())
	Expect(ev.name).To(Equal(name))
	Expect(got).To(Equal(want))
}

func code(err error) int {
	if e, ok := errors.AsType[*rpc.Error](err); ok {
		return e.Code
	}
	return 0
}

func (c *core) wait(t testing.TB, id string) jobs.Info {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	info, err := c.jobs.Wait(ctx, id)
	Expect(err).NotTo(HaveOccurred())
	return info
}

var _ = ginkgo.Describe("Core API", func() {
	ginkgo.It("keeps a plugin job running until its owner finishes it", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		p, _ := c.plugin(t, "sync")

		var job Job
		Expect(p.Call(ctx, "jobs.start", &job, "Sync files")).To(Succeed())
		Expect(job.Title).To(Equal("Sync files"))
		Expect(job.Status).To(Equal("running"))
		Expect(job.EndedAt.IsZero()).To(BeTrue())
		Expect(p.Call(ctx, "jobs.log", nil, job.ID, "copied 3 files")).To(Succeed())
		if out, _ := c.jobs.Output(job.ID); !slices.Equal(out, []string{"copied 3 files"}) {
			ginkgo.Fail(fmt.Sprintf("output %q", out))
		}
		if err := p.Call(ctx, "jobs.finish", &job, job.ID, ""); err != nil || job.Status != "succeeded" || job.EndedAt.IsZero() {
			ginkgo.Fail(fmt.Sprintf("finished %+v, %v", job, err))
		}
		if err := p.Call(ctx, "jobs.finish", nil, job.ID, ""); code(err) != 1 {
			ginkgo.Fail(fmt.Sprintf("finishing a finished job: %v", err))
		}

		Expect(p.Call(ctx, "jobs.start", &job, "Sync again")).To(Succeed())
		if err := p.Call(ctx, "jobs.finish", &job, job.ID, "the disk is full"); err != nil || job.Status != "failed" || job.Error != "the disk is full" {
			ginkgo.Fail(fmt.Sprintf("failed %+v, %v", job, err))
		}
	})

	ginkgo.It("allows logging to any running job", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		p, _ := c.plugin(t, "t3")
		release := make(chan struct{})
		handoff := c.jobs.Start("Hand off", func(ctx context.Context, log func(string)) error { <-release; return nil })

		Expect(p.Call(specCtx, "jobs.log", nil, handoff.ID, "thread created")).To(Succeed())
		if out, _ := c.jobs.Output(handoff.ID); !slices.Equal(out, []string{"thread created"}) {
			ginkgo.Fail(fmt.Sprintf("output %q", out))
		}
		close(release)
		c.wait(t, handoff.ID)
		if err := p.Call(specCtx, "jobs.log", nil, handoff.ID, "too late"); code(err) != 1 {
			ginkgo.Fail(fmt.Sprintf("logging to an ended job: %v", err))
		}
	})

	ginkgo.It("restricts job completion to its owner", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		owner, _ := c.plugin(t, "sync")
		other, _ := c.plugin(t, "t3")
		release := make(chan struct{})
		defer close(release)
		coreJob := c.jobs.Start("Up", func(ctx context.Context, log func(string)) error { <-release; return nil })

		var job Job
		Expect(owner.Call(specCtx, "jobs.start", &job, "Sync files")).To(Succeed())
		for _, id := range []string{job.ID, coreJob.ID} {
			if err := other.Call(specCtx, "jobs.finish", nil, id, ""); code(err) != rpc.CodeNotAllowed {
				ginkgo.Fail(fmt.Sprintf("finishing %s, which another caller started: %v", id, err))
			}
		}
		if info, _ := c.jobs.Info(job.ID); info.Status != jobs.Running {
			ginkgo.Fail(fmt.Sprintf("the job ended: %+v", info))
		}
	})

	ginkgo.It("ends a cancelled job and notifies the plugin", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		p, events := c.plugin(t, "sync")
		var job Job
		Expect(p.Call(ctx, "jobs.start", &job, "Sync files")).To(Succeed())
		Expect(c.jobs.Cancel(job.ID)).To(Succeed())
		Expect(c.wait(t, job.ID).Status).To(Equal(jobs.Cancelled))
		wantEvent(t, next(t, events), "jobs.cancel", `{"id":"`+job.ID+`"}`)
	})

	ginkgo.It("fails outstanding jobs when the plugin stops", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		p, _ := c.plugin(t, "sync")
		var job Job
		Expect(p.Call(ctx, "jobs.start", &job, "Sync files")).To(Succeed())
		p.Close()
		if info := c.wait(t, job.ID); info.Status != jobs.Failed || info.Error != "the sync plugin stopped" {
			ginkgo.Fail(fmt.Sprintf("after the plugin stopped: %+v", info))
		}
	})

	ginkgo.It("opens only web URLs", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		p, _ := c.plugin(t, "t3")
		Expect(p.Call(ctx, "clients.openURL", nil, "https://example.com/sign-in")).To(Succeed())
		for _, page := range []string{"file:///etc/passwd", "javascript:alert(1)", "example.com"} {
			if err := p.Call(ctx, "clients.openURL", nil, page); code(err) != 1 {
				ginkgo.Fail(fmt.Sprintf("opening %q: %v", page, err))
			}
		}
		Expect(slices.Equal(c.opened, []string{"https://example.com/sign-in"})).To(BeTrue())
	})
})
