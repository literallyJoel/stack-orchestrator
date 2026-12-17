package coreapi

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeWatchers records the watchers StatsAPI starts, by the channel that
// closes with each one's stream.
type fakeWatchers struct {
	mu       sync.Mutex
	watching map[<-chan struct{}]bool
}

func (f *fakeWatchers) watch(done <-chan struct{}, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if on {
		f.watching[done] = true
	} else {
		delete(f.watching, done)
	}
}

func (f *fakeWatchers) all() []<-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []<-chan struct{}
	for done := range f.watching {
		out = append(out, done)
	}
	return out
}

func statsCore(t testing.TB) (*core, *fakeWatchers, *StatsAPI) {
	t.Helper()
	c := newCore(t)
	plugintest.Install(t, c.plugins, `{"id":"dash","name":"Dashboard","version":"1.0.0","contracts":{"protocol":"^0.1.0"},"capabilities":["stats"]}`)
	watchers := &fakeWatchers{watching: map[<-chan struct{}]bool{}}
	api := NewStats(New(c.jobs, c.settings, nil, nil, nil), func(_ context.Context, stackID string) (stats.Snapshot, error) {
		return stats.Snapshot{StackID: stackID}, nil
	}, watchers.watch)
	api.Register(c.srv)
	return c, watchers, api
}

var _ = ginkgo.Describe("Stats API", func() {
	ginkgo.It("delivers samples only during a watch", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, watchers, api := statsCore(t)
		p, events := c.plugin(t, "dash")

		var snap stats.Snapshot
		if err := p.Call(ctx, "stats.snapshot", &snap, "dev"); err != nil || snap.StackID != "dev" {
			ginkgo.Fail(fmt.Sprintf("snapshot %+v, %v", snap, err))
		}

		for range 2 {
			Expect(p.Call(ctx, "stats.watch", nil, true)).To(Succeed())
		}
		Expect(len(watchers.all())).To(BeNumerically("==", 1))
		checkSample := func(stack string) {
			t.Helper()
			ev := next(t, events)
			var sample stats.Snapshot
			if err := json.Unmarshal([]byte(ev.data), &sample); err != nil || ev.name != stats.SampleEvent || sample.StackID != stack {
				ginkgo.Fail(fmt.Sprintf("expected a sample for %s, got %+v, %v", stack, ev, err))
			}
		}
		api.Publish(stats.Snapshot{StackID: "dev"})
		checkSample("dev")
		Expect(p.Call(ctx, "stats.watch", nil, false)).To(Succeed())
		Expect(len(watchers.all())).To(BeNumerically("==", 0))
		api.Publish(stats.Snapshot{StackID: "ignored"})
		Expect(p.Call(ctx, "stats.watch", nil, true)).To(Succeed())
		api.Publish(stats.Snapshot{StackID: "new"})
		checkSample("new")
	})

	ginkgo.It("ends a watch when its stream closes", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, watchers, _ := statsCore(t)
		p, _ := c.plugin(t, "dash")
		Expect(p.Call(ctx, "stats.watch", nil, true)).To(Succeed())

		p.Close()
		select {
		case <-watchers.all()[0]:
		case <-time.After(2 * time.Second):
			ginkgo.Fail("the watcher's channel stayed open after the plugin's stream closed")
		}
	})

	ginkgo.It("requires the stats capability", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, watchers, _ := statsCore(t)
		plugintest.Install(t, c.plugins, `{"id":"bare","name":"Bare","version":"1.0.0","contracts":{"protocol":"^0.1.0"}}`)
		p, _ := c.plugin(t, "bare")
		if err := p.Call(ctx, "stats.snapshot", nil, "dev"); code(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("stats.snapshot: %v", err))
		}
		if err := p.Call(ctx, "stats.watch", nil, true); code(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("stats.watch: %v", err))
		}
		Expect(watchers.all()).To(BeEmpty(), "the refused request started sampling")
	})
})
