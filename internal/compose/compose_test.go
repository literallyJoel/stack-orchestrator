package compose

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Compose discovery", func() {
	ginkgo.It("reads container arrays and newline-delimited records", func() {
		array := []byte(`[{"Name":"proj-web-1","Service":"web","State":"running","Status":"Up 2 minutes"}]`)
		lines := []byte("{\"Name\":\"proj-web-1\",\"Service\":\"web\",\"State\":\"running\",\"Status\":\"Up 2 minutes\"}\n" +
			"{\"Name\":\"proj-db-1\",\"Service\":\"db\",\"State\":\"exited\",\"Status\":\"Exited (0)\"}\n")

		got, err := parseContainers(array)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got[0].Service).To(Equal("web"))
		got, err = parseContainers(lines)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(2))
		Expect(got[1].State).To(Equal("exited"))
		got, err = parseContainers(nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(BeEmpty())
	})

	ginkgo.It("sorts services and reads sources and health checks", func() {
		out := []byte(`{"name":"p","services":{
		"web":{"image":"app:dev","build":{"context":"/work/app"},"healthcheck":{"test":["CMD","true"]},"labels":{"traefik.enable":"true"}},
		"db":{"image":"mysql:8.0","healthcheck":{"disable":true}},
		"api":{"build":{"context":"/work/api"},"healthcheck":{"test":["NONE"]}}}}`)
		got, err := ParseServices(out)
		Expect(err).NotTo(HaveOccurred())
		want := []Service{
			{Name: "api", Context: "/work/api"},
			{Name: "db", Image: "mysql:8.0"},
			{Name: "web", Image: "app:dev", Context: "/work/app", Healthcheck: true, Labels: map[string]string{"traefik.enable": "true"}},
		}
		Expect(got).To(Equal(want))
	})

	ginkgo.It("sorts and deduplicates profiles", func() {
		got := parseProfiles([]byte("payment-functions\nopenapi-studio\n\nopenapi-studio\n"))
		want := []string{"openapi-studio", "payment-functions"}
		Expect(got).To(Equal(want))
		if got := parseProfiles(nil); got == nil || len(got) != 0 {
			ginkgo.Fail(fmt.Sprintf("empty output: got %#v", got))
		}
	})

	ginkgo.It("removes stray containers within a single Docker context", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		script := `#!/bin/sh
test "$DOCKER_CONTEXT" = dev && test -f compose.yml || exit 8
case "$1" in
ps) printf "dev-old-1\told\ndev-web-1\tweb\n";;
stop|rm) printf '%s\n' "$@" >> removed;;
*) exit 9;;
esac
`
		project := Project{Name: "dev", Files: []string{filepath.Join(dir, "compose.yml")}, Env: []string{"DOCKER_CONTEXT=dev"}}
		Expect(os.WriteFile(project.Files[0], nil, 0o600)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		Expect(RemoveStrays(ctx, project, []string{"web"}, func(string) {})).To(Succeed())
		got, err := os.ReadFile(filepath.Join(dir, "removed"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(got)).To(Equal("stop\ndev-old-1\nrm\ndev-old-1\n"))
	})
})
