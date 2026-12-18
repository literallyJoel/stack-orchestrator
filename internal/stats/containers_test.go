package stats

import (
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeDocker answers as docker does for two running containers, listed in a
// different order by stats and inspect.
const fakeDocker = `#!/bin/sh
case "$1" in
stats)
  printf '%s\n' '{"Name":"dev-db-1","CPUPerc":"1.50%","MemUsage":"512MiB / 2GiB","NetIO":"1.5kB / 2MB"}'
  printf '%s\n' '{"Name":"dev-web-1","CPUPerc":"0.00%","MemUsage":"10.5MiB / 1.944GiB","NetIO":"0B / 0B"}'
  ;;
inspect)
  printf '/dev-web-1\t3\n/dev-db-1\t0\n'
  ;;
*) exit 9;;
esac
`

var _ = ginkgo.Describe("Container usage", func() {
	ginkgo.It("parses Docker output", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDocker), 0o700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		project := compose.Project{Name: "dev", Files: []string{filepath.Join(dir, "compose.yml")}}
		containers := []compose.Container{
			{Name: "dev-web-1", Service: "web", State: "running"},
			{Name: "dev-db-1", Service: "db", State: "running"},
			{Name: "dev-old-1", Service: "old", State: "exited"},
		}

		got, err := ContainerUsage(ctx, project, containers)
		Expect(err).NotTo(HaveOccurred())
		want := []Container{
			{Service: "db", Container: "dev-db-1", CPUPercent: 1.5, MemoryBytes: 512 << 20, MemoryLimitBytes: 2 << 30, NetworkInBytes: 1500, NetworkOutBytes: 2_000_000},
			{Service: "web", Container: "dev-web-1", MemoryBytes: 11010048, MemoryLimitBytes: 2087354105, Restarts: 3},
		}
		Expect(got).To(Equal(want))
	})

	ginkgo.It("skips Docker when nothing runs", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		// No docker is on PATH here, so asking it would fail.
		t.Setenv("PATH", t.TempDir())
		got, err := ContainerUsage(ctx, compose.Project{}, []compose.Container{{Name: "dev-old-1", State: "exited"}})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).NotTo(BeNil())
		Expect(got).To(BeEmpty())
	})

	ginkgo.It("rejects unknown units", func() {
		_, err := parseStats(`{"Name":"a","CPUPerc":"0%","MemUsage":"1XB / 2MiB","NetIO":"0B / 0B"}`)
		Expect(err).To(HaveOccurred(), "an unknown unit was accepted")
	})
})
