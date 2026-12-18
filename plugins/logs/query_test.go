package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type workspace struct {
	batch logging.Batch
	err   error
}

func (workspace) LogScope(_ context.Context, stack string) (logging.Scope, error) {
	if stack != "shop" {
		return logging.Scope{}, errors.New("unavailable")
	}
	return logging.Scope{Stack: stack, Project: "shop-prod"}, nil
}
func (w workspace) LogEntries(_ context.Context, q logging.Request) (logging.Batch, error) {
	if q.Stack != "shop" {
		return logging.Batch{}, errors.New("wrong stack")
	}
	w.batch.Entries = slices.Clone(w.batch.Entries)
	if q.MarkersOnly {
		w.batch.Entries = slices.DeleteFunc(w.batch.Entries, func(e Entry) bool { return e.Marker == "" })
	}
	return w.batch, w.err
}

func withStore(w workspace, handler http.HandlerFunc) *service {
	server := httptest.NewServer(handler)
	ginkgo.DeferCleanup(server.Close)
	store, err := newVictoria(server.URL, "test-only")
	Expect(err).NotTo(HaveOccurred())
	return &service{core: w, store: store, exclude: []string{"internal"}}
}

var _ = ginkgo.Describe("Searching a stack", func() {
	end := time.Date(2026, 12, 18, 14, 10, 0, 0, time.UTC)
	query := Query{Stack: "shop", Seconds: 60, End: end}

	ginkgo.It("combines search results and contextual events without counting markers as errors", func(ctx ginkgo.SpecContext) {
		source := workspace{batch: logging.Batch{Entries: []Entry{
			{Time: end, Source: "metrics", Service: "api", Level: "error", Message: "Slow query"},
			{Time: end, Source: "metrics", Service: "internal", Level: "error", Message: "Slow private query"},
			{Time: end, Source: "metrics", Service: "web", Level: "error", Message: "Slow request"},
			{Time: end, Source: "metrics", Service: "api", Level: "info", Message: "Slow reader"},
			{Time: end, Source: "metrics", Service: "api", Level: "error", Message: "Timeout"},
			{Time: end.Add(-time.Minute), Source: "release", Marker: "Release", Level: "info", Message: "Updated"},
		}, Unavailable: []string{"offline"}}}
		svc := withStore(source, func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.FormValue("query"), `NOT service:="internal"`) || r.Header.Get("Authorization") != "Bearer test-only" {
				http.Error(w, "invalid request", 400)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/hits") {
				fmt.Fprint(w, `{"hits":[{"fields":{"level":"error"},"timestamps":["2026-12-18T14:09:20Z"],"values":[8]},{"fields":{"level":"fatal"},"timestamps":["2026-12-18T14:09:20Z"],"values":[2]}]}`)
				return
			}
			fmt.Fprintln(w, `{"_time":"2026-12-18T14:09:20Z","project":"shop-prod","service":"api","_msg":"slow request","fields.token":"hidden","fields.id":"123"}`)
			fmt.Fprintln(w, `{"_time":"2026-12-18T14:09:21Z","project":"other","_msg":"outside project"}`)
			fmt.Fprintln(w, `{"_time":"2026-12-18T14:09:22Z","project":"shop-prod","service":"internal","_msg":"excluded"}`)
			fmt.Fprintln(w, `{"_time":"2025-01-01T00:00:00Z","project":"shop-prod","_msg":"earlier"}`)
		})
		q := query
		q.Services, q.Level, q.Text = []string{"api"}, "error", "slow"
		result, err := svc.Search(ctx, q)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Entries).To(HaveExactElements(HaveField("Message", "Updated"), HaveField("Message", "slow request"), HaveField("Message", "Slow query")))
		Expect(result.Entries[1].Fields).To(Equal(map[string]string{"token": "[redacted]", "id": "123"}))
		Expect(result.Buckets).To(HaveLen(60))
		Expect(result.Buckets[20]).To(Equal(Bucket{Time: end.Add(-40 * time.Second), Count: 10, Errors: 10}))
		Expect(result.Warnings).To(ContainElement(ContainSubstring("offline")))
		recent, err := svc.Recent(ctx, "shop")
		Expect(err).NotTo(HaveOccurred())
		Expect(recent).To(HaveExactElements(HaveField("Message", "Updated")))
	})

	ginkgo.It("retains the newest bounded response on source and histogram failures", func(ctx ginkgo.SpecContext) {
		svc := withStore(workspace{err: errors.New("private detail")}, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/hits") {
				http.Error(w, "failure", 503)
				return
			}
			for i := 0; i < 1001; i++ {
				fmt.Fprintln(w, `{"_time":"2026-12-18T14:09:59Z","project":"shop-prod","_msg":"password=test"}`)
			}
		})
		result, err := svc.Search(ctx, query)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Truncated).To(BeTrue())
		Expect(result.Entries).To(HaveLen(1000))
		Expect(result.Entries[0].Message).To(Equal("[redacted]"))
		Expect(result.Warnings).To(HaveLen(2))
		Expect(result.Warnings).NotTo(ContainElement(ContainSubstring("private")))
	})

	ginkgo.It("rejects invalid scope, ranges and filters before contacting storage", func(ctx ginkgo.SpecContext) {
		svc := withStore(workspace{}, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
		for _, q := range []Query{
			{Stack: "other", Seconds: 60}, {Stack: "shop", Seconds: 604801}, {Stack: "shop", Seconds: 0},
			{Stack: "shop", Seconds: 60, Services: []string{"internal"}}, {Stack: "shop", Seconds: 60, Field: "raw | stats", Value: "x"},
			{Stack: "shop", Seconds: 60, Level: "invalid"},
			{Stack: "shop", Seconds: 60, Field: "request_id"},
		} {
			_, err := svc.Search(ctx, q)
			Expect(err).To(HaveOccurred())
		}
		svc.projects = []string{"another"}
		_, err := svc.Volume(ctx, "shop")
		Expect(err).To(MatchError(ContainSubstring("not selected")))
	})

	ginkgo.It("keeps the bearer token on the configured endpoint and suppresses backend error bodies", func(ctx ginkgo.SpecContext) {
		for _, endpoint := range []string{"http://external.invalid", "https://name:pw@host", "https://host?auth=token", "file:///private"} {
			_, err := newVictoria(endpoint, "")
			Expect(err).To(HaveOccurred())
		}
		svc := withStore(workspace{}, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/new" {
				w.WriteHeader(200)
				return
			}
			w.Header().Set("Location", "/new")
			http.Error(w, "private detail", 307)
		})
		_, err := svc.Search(ctx, query)
		Expect(err).To(MatchError(ContainSubstring("307")))
		Expect(err.Error()).NotTo(ContainSubstring("private detail"))
	})

	ginkgo.It("requires distinct project names for collection", func() {
		for _, projects := range [][]string{nil, {"shop", "shop"}, {"bad name"}} {
			_, err := vectorConfig(settings{Projects: projects})
			Expect(err).To(HaveOccurred())
		}
	})
})
