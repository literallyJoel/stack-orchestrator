package coreapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type logFeeds map[string][]logging.Entry

func (feeds logFeeds) Contributors(point string) ([]string, error) {
	if point != "core.logSource" {
		return nil, errors.New("invalid point")
	}
	ids := []string{}
	for id := range feeds {
		ids = append(ids, id)
	}
	return ids, nil
}
func (feeds logFeeds) CallContributor(ctx context.Context, id, method string, args []json.RawMessage) (json.RawMessage, error) {
	var request logging.Request
	if method != "core.logSource.Entries" || len(args) != 1 || json.Unmarshal(args[0], &request) != nil || request.Stack != "prod" {
		return nil, errors.New("unexpected scope or method")
	}
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("unbounded read")
	}
	if feeds[id] == nil {
		return nil, errors.New("private provider diagnostics")
	}
	return json.Marshal(feeds[id])
}

var _ = ginkgo.Describe("Logging contract", func() {
	ginkgo.It("lets independent readers query all sources and isolates failures, identities and private data", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		now := time.Now().UTC()
		feeds := logFeeds{
			"build":   {{Source: "other", Message: "built", Time: now.Add(-time.Second), Fields: map[string]string{"password": "dummy", "version": "v2"}}, {Message: "stale", Time: now.Add(-time.Hour)}},
			"health":  {{Message: "unhealthy", Marker: "Health check", Time: now}},
			"offline": nil,
		}
		New(c.jobs, c.settings, nil, nil, nil).RegisterLogging(c.srv, feeds, func(stack string) (logging.Scope, error) {
			if stack != "prod" {
				return logging.Scope{}, errors.New("unknown stack")
			}
			return logging.Scope{Stack: stack, Project: "shop"}, nil
		})
		q := logging.Request{Stack: "prod", Start: now.Add(-time.Minute), End: now, Limit: 10}
		for _, id := range []string{"explorer", "archive"} {
			plugintest.Install(t, c.plugins, `{"id":"`+id+`","name":"Reader","version":"1.0.0","contracts":{"protocol":"^0.1.0"},"capabilities":["logReader"]}`)
			reader, _ := c.plugin(t, id)
			var scope logging.Scope
			Expect(reader.Call(ctx, "logging.scope", &scope, "prod")).To(Succeed())
			Expect(scope.Project).To(Equal("shop"))
			var batch logging.Batch
			Expect(reader.Call(ctx, "logging.entries", &batch, q)).To(Succeed())
			Expect(batch.Unavailable).To(Equal([]string{"offline"}))
			Expect(batch.Entries).To(HaveLen(2))
			Expect(batch.Entries[0].Marker).To(Equal("Health check"))
			Expect(batch.Entries[1].Source).To(Equal("build"))
			Expect(batch.Entries[1].Fields).To(Equal(map[string]string{"password": "[redacted]", "version": "v2"}))
			markers := q
			markers.MarkersOnly = true
			var events logging.Batch
			Expect(reader.Call(ctx, "logging.entries", &events, markers)).To(Succeed())
			Expect(events.Entries).To(HaveExactElements(HaveField("Message", "unhealthy")))
			invalid := q
			invalid.Limit = 5000
			Expect(reader.Call(ctx, "logging.entries", nil, invalid)).To(HaveOccurred())
			invalid = q
			invalid.Stack = "unknown"
			Expect(reader.Call(ctx, "logging.entries", nil, invalid)).To(HaveOccurred())
		}
		plugintest.Install(t, c.plugins, `{"id":"other","name":"Other","version":"1.0.0","contracts":{"protocol":"^0.1.0"}}`)
		other, _ := c.plugin(t, "other")
		Expect(code(other.Call(ctx, "logging.entries", nil, q))).To(Equal(rpc.CodeNotAllowed))
		Expect(code(other.Call(ctx, "logging.scope", nil, "prod"))).To(Equal(rpc.CodeNotAllowed))
	})
})
