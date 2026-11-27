package compose

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Compose hooks", func() {
	ginkgo.It("add files without exposing credential commands to inspection", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		dir := t.TempDir()
		base := filepath.Join(dir, "compose.yaml")
		extra := filepath.Join(dir, "extra.json")
		Expect(os.WriteFile(extra, []byte("{}"), 0o600)).To(Succeed())
		p := Project{
			Name: "example", Files: []string{base}, Profiles: []string{"dev"},
			Hook: &Hook{
				Command: `cat > request.json
printf '%s' '{"files":["extra.json"],"environment":{"LOCAL_MODE":"1"},"secretCommands":{"API_TOKEN":["sh","-c","touch accessed && printf example-token"]}}'`,
				Workspace: dir, Overlay: "review", Worktrees: map[string]string{"repo": "/checkout"},
				Branches: map[string]string{"repo": "main"},
			},
		}
		resolved, err := Prepare(ctx, p)
		Expect(err).NotTo(HaveOccurred())
		Expect(slices.Equal(resolved.Files, []string{base, extra})).To(BeTrue())
		Expect(slices.Equal(resolved.Env, []string{"LOCAL_MODE=1"})).To(BeTrue())
		request, err := os.ReadFile(filepath.Join(dir, "request.json"))
		Expect(err).NotTo(HaveOccurred())
		var input struct {
			Project, Overlay    string
			Worktrees, Branches map[string]string
			Profiles            []string
		}
		Expect(json.Unmarshal(request, &input)).To(Succeed())
		Expect(input.Project).To(Equal("example"))
		Expect(input.Overlay).To(Equal("review"))
		Expect(maps.Equal(input.Worktrees, p.Hook.Worktrees)).To(BeTrue())
		Expect(maps.Equal(input.Branches, p.Hook.Branches)).To(BeTrue())
		Expect(slices.Equal(input.Profiles, p.Profiles)).To(BeTrue())

		if _, err := os.Stat(filepath.Join(dir, "accessed")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("inspection ran the credential command: %v", err))
		}

		docker := filepath.Join(dir, "docker")
		Expect(os.WriteFile(docker, []byte("#!/bin/sh\nprintf 'token=%s\\n' \"$API_TOKEN\"\n"), 0o700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		var lines []string
		Expect(Up(resolved)(ctx, func(line string) { lines = append(lines, line) })).To(Succeed())
		if output := strings.Join(lines, "\n"); !strings.Contains(output, "token=[redacted]") || strings.Contains(output, "example-token") {
			ginkgo.Fail(fmt.Sprintf("unexpected Compose output: %s", output))
		}
	})
})
