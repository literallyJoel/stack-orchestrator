package server

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Approval service", func() {
	// The host package's fake plugin asks approvals.request for an interrupting
	// action. The request reaches the apps as an event and the pending list,
	// the answer from ApprovalService.Decide goes back to the plugin, and the
	// audit log records it.
	ginkgo.It("delivers the user’s decision to the requesting plugin", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		exe := plugintest.Build(t, "../plugin/host/testdata/fakeplugin")
		srv := New(shortDir(t), nil)
		asked := make(chan approvals.Request, 1)
		srv.Deps.approvals.Emit = func(name string, data any) {
			if name == approvals.RequestedEvent {
				asked <- data.(approvals.Request)
			}
		}
		srv.Start()
		ginkgo.DeferCleanup(srv.Stop)
		call := func(method string, args ...any) json.RawMessage {
			t.Helper()
			raw := make([]json.RawMessage, len(args))
			for i, a := range args {
				raw[i], _ = json.Marshal(a)
			}
			out, err := srv.RPC.Call(ctx, method, raw)
			Expect(err).NotTo(HaveOccurred())
			return out
		}
		manifest := `{"id": "fake", "name": "Fake", "version": "1.0.0",
		"contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0"}, "server": {"command": ["bin/fake", "ask-approval"]}}`
		call("PluginService.InstallFile", writePluginArchive(t, manifest, map[string][]byte{"bin/fake": exe}))
		call("PluginService.Enable", "fake")

		var req approvals.Request
		select {
		case req = <-asked:
		case <-time.After(10 * time.Second):
			ginkgo.Fail("the plugin's request never reached the apps")
		}
		Expect(req.Tool).To(Equal("fake.restart"))
		Expect(req.Plugin).To(Equal("fake"))
		Expect(req.Caller).To(Equal(string(identity.Plugin("fake"))))
		Expect(req.Badge).To(Equal("interrupting"))
		Expect(req.Summary).To(Equal("Restart the stack"))
		service := &ApprovalService{d: srv.Deps}
		if pending := service.Pending(); len(pending) != 1 || pending[0].ID != req.ID {
			ginkgo.Fail(fmt.Sprintf("pending = %+v", pending))
		}
		Expect(service.Decide(req.ID, true)).To(Succeed())

		Eventually(func() []string {
			var logs []string
			Expect(json.Unmarshal(call("PluginService.Logs", "fake", 100), &logs)).To(Succeed())
			return logs
		}, 10*time.Second, 10*time.Millisecond).Should(ContainElement(And(ContainSubstring("approval answer"), ContainSubstring("true"))))
		entries, err := srv.tools.recentAudit(1)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(HaveLen(1))
		if e := entries[0]; e.Tool != "fake.restart" || e.Caller != "plugin:fake" || e.Tier != "interrupting" || e.Result != approvals.ResultOK {
			ginkgo.Fail(fmt.Sprintf("audit entry = %+v", e))
		}
	})

	ginkgo.It("declines and audits cancelled requests", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		d := &Deps{AppDir: t.TempDir(), Emit: func(string, any) {}}
		ctx, cancel := context.WithCancel(identity.WithCaller(specCtx, identity.Plugin("fake")))
		cancel()
		Expect((&ApprovalService{d: d}).request(ctx, "fake.restart", "interrupting", "")).To(BeFalse(), "a cancelled request was approved")
		entries, err := (&agentTools{d: d}).recentAudit(1)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(HaveLen(1))
		Expect(entries[0].Result).To(Equal(approvals.ResultDeclined))
		Expect(entries[0].Caller).To(Equal("plugin:fake"))
	})
})
