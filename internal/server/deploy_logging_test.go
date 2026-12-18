package server

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func serverWithRollout(t testing.TB, now time.Time) (*Server, *PluginService) {
	t.Helper()
	root := t.TempDir()
	srv, plugins := deployServer(t, root, config.Stack{ProjectName: "shop-prod"})
	path := filepath.Join(protocol.DataDir(srv.Deps.AppDir, "deploy"), "history.json")
	Expect(store.WriteJSON(path, map[string]any{root + "/prod": []any{map[string]any{
		"stack": "prod", "kind": "rollout", "status": "failed", "ref": "v5", "endedAt": now,
	}}})).To(Succeed())
	Expect(callPlugin(t, srv, "deploy.History", "prod")).To(ContainSubstring("v5"))
	return srv, plugins
}

var _ = ginkgo.Describe("Deployment log source", func() {
	ginkgo.It("works with an independent reader and no logging platform installed", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		now := time.Now().UTC()
		srv, plugins := serverWithRollout(t, now)
		plugintest.Install(t, plugins.store, `{"id":"archive","name":"Archive","version":"1.0.0","contracts":{"protocol":"^0.1.0"},"capabilities":["logReader"]}`)
		reader := identity.WithCaller(ctx, identity.Plugin("archive"))
		request, err := json.Marshal(logging.Request{Stack: "prod", Start: now.Add(-time.Minute), End: now, Limit: 10})
		Expect(err).NotTo(HaveOccurred())
		out, err := srv.CoreAPI().Call(reader, "logging.entries", []json.RawMessage{request})
		Expect(err).NotTo(HaveOccurred())
		var batch logging.Batch
		Expect(json.Unmarshal(out, &batch)).To(Succeed())
		Expect(batch.Entries).To(HaveLen(1))
		Expect(batch.Entries[0].Source).To(Equal("deploy"))
		Expect(batch.Entries[0].Message).To(Equal("rollout v5 failed"))
	})
})
