package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// toolRow is a tool as testdata/mcp-tools.json records it.
type toolRow struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Tier        string         `json:"tier"`
	AsksFirst   bool           `json:"asksFirst"`
	InputSchema map[string]any `json:"inputSchema"`
}

func capturedTools(t testing.TB) []toolRow {
	t.Helper()
	raw, err := os.ReadFile("testdata/mcp-tools.json")
	Expect(err).NotTo(HaveOccurred())
	var tools []toolRow
	Expect(json.Unmarshal(raw, &tools)).To(Succeed())
	return tools
}

var _ = ginkgo.Describe("Core tools", func() {
	ginkgo.It("require permission to invoke tools", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := New(shortDir(t), nil)
		plugintest.Install(t, srv.installedPlugins, `{"id": "deploy", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}, "capabilities": ["tools"]}`)
		plugintest.Install(t, srv.installedPlugins, `{"id": "bare", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}}`)
		call := func(c identity.Caller) error {
			_, err := srv.tools.core.call(identity.WithCaller(ctx, c), "jobs.list", nil)
			return err
		}

		Expect(call(identity.Plugin("deploy"))).To(Succeed())
		Expect(call(identity.Agent("claude-code"))).To(Succeed())
		var refused *rpc.Error
		if err := call(identity.Plugin("bare")); !errors.As(err, &refused) || refused.Code != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("a plugin without the capability got %v, want code %d", err, rpc.CodeNotAllowed))
		}
	})

	// The fixture captures the agent-facing schema before the move to coreapi.
	// The MCP integration specs also check it through the plugin.
	ginkgo.It("preserve the existing agent-facing declarations", func() {
		t := ginkgo.GinkgoTB()
		var got []toolRow
		for _, tool := range coreapi.Tools() {
			var schema map[string]any
			Expect(json.Unmarshal(tool.Input, &schema)).To(Succeed())
			got = append(got, toolRow{tool.Name, tool.Description, tool.Badge, tool.AsksByDefault(), schema})
		}
		if want := capturedTools(t); len(got) != 42 || !reflect.DeepEqual(got, want) {
			ginkgo.Fail(fmt.Sprintf("the core's tools differ from testdata/mcp-tools.json:\n got %+v\nwant %+v", got, want))
		}
	})

	ginkgo.It("provide one handler per tool", func() {
		handlers := (&coreTools{d: &Deps{}}).handlers()
		if declared := len(coreapi.Tools()); len(handlers) != declared {
			ginkgo.Fail(fmt.Sprintf("%d handlers for %d declared tools", len(handlers), declared))
		}
		for _, c := range coreapi.Tools() {
			Expect(handlers[c.Method]).NotTo(BeNil())
		}
	})

	ginkgo.It("require permission to list tools", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := New(shortDir(t), nil)
		plugintest.Install(t, srv.installedPlugins, `{"id": "deploy", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}, "capabilities": ["tools"]}`)
		plugintest.Install(t, srv.installedPlugins, `{"id": "bare", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}}`)
		list := func(id string) ([]coreapi.Tool, error) {
			raw, err := srv.CoreAPI().Call(identity.WithCaller(ctx, identity.Plugin(id)), "tools.list", nil)
			var tools []coreapi.Tool
			if err == nil {
				err = json.Unmarshal(raw, &tools)
			}
			return tools, err
		}

		if tools, err := list("deploy"); err != nil || len(tools) != 42 || tools[0].Method == "" || tools[0].Input == nil {
			ginkgo.Fail(fmt.Sprintf("a plugin with the capability got %d tools, %v", len(tools), err))
		}
		var refused *rpc.Error
		if _, err := list("bare"); !errors.As(err, &refused) || refused.Code != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("a plugin without the capability got %v, want code %d", err, rpc.CodeNotAllowed))
		}
	})
})
