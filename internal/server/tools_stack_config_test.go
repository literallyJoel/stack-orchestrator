package server

import (
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Stack configuration tools", func() {
	ginkgo.It("preserve fields omitted from a patch", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		app := t.TempDir()
		m := newAgentTools(&Deps{AppDir: app, Emit: func(string, any) {}}, nil)
		Expect(callTool[any](t, m, "workspace_set", map[string]any{"path": root})).Error().NotTo(HaveOccurred())
		file := filepath.Join(root, "compose.yaml")
		Expect(os.WriteFile(file, []byte("services: {}\n"), 0o600)).To(Succeed())
		docker := filepath.Join(root, "docker")
		Expect(os.WriteFile(docker, []byte("#!/bin/sh\nprintf '%s' '{\"services\":{}}'\n"), 0o700)).To(Succeed())
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))

		got, err := callTool[config.Stack](t, m, "stack_config_update", map[string]any{
			"create": true, "name": "Local stack", "projectName": "local", "composeFiles": []string{file},
			"profiles": []string{"dev"}, "composeHook": `printf '%s' '{}'`,
			"serviceTags": map[string][]string{"redis": {"Platform/Cache", "Local"}},
		})
		Expect(err).NotTo(HaveOccurred())
		want := got
		want.ComposeHook = ""
		got, err = callTool[config.Stack](t, m, "stack_config_update", map[string]any{"composeHook": ""})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(want))
		Expect(callTool[any](t, m, "stack_config_update", map[string]any{"composeFiles": []string{}})).Error().To(HaveOccurred(), "empty Compose file list passed validation")
		got, err = callTool[config.Stack](t, m, "stack_config_get", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(want))
		Expect(callTool[any](t, m, "stack_config_update", map[string]any{"serviceTags": map[string][]string{}})).Error().NotTo(HaveOccurred())
		got, err = callTool[config.Stack](t, m, "stack_config_get", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.ServiceTags).To(BeEmpty())
	})
})
