package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/checks"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Diagnostic tools", func() {
	ginkgo.It("return findings and recheck an approved fix", func() {
		t := ginkgo.GinkgoTB()
		root, app := t.TempDir(), t.TempDir()
		manager := jobs.NewManager(nil)
		m := newAgentTools(&Deps{AppDir: app, Emit: func(string, any) {}, Jobs: manager, Checks: checks.New(manager)}, nil)
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.ActiveStackID = "local"
			set.PutStack(config.Stack{ID: "local", ComposeFiles: []string{filepath.Join(root, "compose.yaml")}})
			return nil
		})).To(Succeed())
		_, err := callTool[any](t, m, "stack_config_update", map[string]any{"checks": []config.Check{
			{ID: "workspace", Name: "Workspace", Run: `test "$ORCHESTRATOR_WORKSPACE" -ef "$PWD" && echo verbose-output`},
			{ID: "local-service", Name: "Local service", Run: "test -f service.ready", Fixes: []config.CheckFix{{ID: "create", Label: "Create it", Run: "touch service.ready"}}},
			{ID: "optional", Name: "Optional", Run: "test -f optional-mode", Warning: true, Hint: "Choose an optional mode.", Fixes: []config.CheckFix{
				{ID: "enable", Label: "Enable", Run: "printf enabled > optional-mode"},
				{ID: "disable", Label: "Disable", Run: "printf disabled > optional-mode"},
			}},
		}})
		Expect(err).NotTo(HaveOccurred())
		encoded, err := callTool[json.RawMessage](t, m, "checks_run", nil)
		Expect(err).NotTo(HaveOccurred())
		for _, unwanted := range []string{"verbose-output", "touch service.ready", `"name":"Workspace"`} {
			Expect(string(encoded)).NotTo(ContainSubstring(unwanted))
		}
		type compactReport struct {
			Counts   map[checks.Status]int `json:"counts"`
			Findings []checks.Finding      `json:"findings"`
			Job      string                `json:"job"`
		}
		var report compactReport
		Expect(json.Unmarshal(encoded, &report)).To(Succeed())
		if counts := report.Counts; counts[checks.Passed] != 1 || counts[checks.Warning] != 1 || counts[checks.Failed] != 1 {
			ginkgo.Fail(fmt.Sprintf("unexpected statuses: %+v", report))
		}
		Expect(callTool[any](t, m, "checks_fix", map[string]any{"check": "local-service", "job": "old-job"})).Error().To(HaveOccurred(), "a stale report let the caller apply a fix")
		report, err = callTool[compactReport](t, m, "checks_fix", map[string]any{"check": "local-service", "job": report.Job})
		Expect(err).NotTo(HaveOccurred())
		if counts := report.Counts; counts[checks.Passed] != 2 || counts[checks.Warning] != 1 || counts[checks.Failed] != 0 {
			ginkgo.Fail(fmt.Sprintf("fix did not recheck just its finding: %+v", report))
		}
		findings := report.Findings
		Expect(findings).To(HaveLen(1))
		Expect(findings[0].Fixes).To(HaveLen(2))
		Expect(findings[0].Fixes[1].ID).To(Equal("disable"))
		args := map[string]any{"check": "optional", "job": report.Job}
		Expect(callTool[any](t, m, "checks_fix", args)).Error().To(HaveOccurred(), "check with multiple fixes accepted an omitted choice")
		args["fix"] = "disable"
		report, err = callTool[compactReport](t, m, "checks_fix", args)
		Expect(err).NotTo(HaveOccurred())
		mode, err := os.ReadFile(filepath.Join(root, "optional-mode"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(mode)).To(Equal("disabled"))
		Expect(report.Counts[checks.Passed]).To(BeNumerically("==", 3))
	})
})
