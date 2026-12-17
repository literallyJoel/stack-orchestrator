package mapping

import (
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Service mapping", func() {
	ginkgo.It("chooses the repository with the build context", func() {
		root := filepath.Join(string(filepath.Separator), "sr")
		repos := []workspace.Repo{
			{Name: "docker-development-environment", Path: filepath.Join(root, "docker-development-environment")},
			{Name: "payment-functions", Path: filepath.Join(root, "payment-functions")},
			{Name: "payment-functions-tools", Path: filepath.Join(root, "payment-functions", "tools")},
		}
		dde := filepath.Join(root, "docker-development-environment")
		services := []compose.Service{
			{Name: "dev-box", Image: "sr-dev/box:uk", Context: dde},
			{Name: "mysql-db", Context: filepath.Join(dde, "mysql-db")},
			{Name: "payment-functions-uk", Context: filepath.Join(root, "payment-functions")},
			{Name: "payment-tooling", Context: filepath.Join(root, "payment-functions", "tools", "bin")},
			{Name: "redis", Image: "redis:7.0"},
			{Name: "outside", Context: filepath.Join(root, "elsewhere")},
			{Name: "prefix-only", Context: filepath.Join(root, "payment-functions-old")},
		}
		want := map[string][]string{
			"dev-box":              {"docker-development-environment"},
			"mysql-db":             {"docker-development-environment"},
			"payment-functions-uk": {"payment-functions"},
			"payment-tooling":      {"payment-functions-tools"},
			"redis":                {},
			"outside":              {},
			"prefix-only":          {},
		}
		for _, svc := range services {
			Expect(Candidate(svc, repos)).To(Equal(want[svc.Name]))
		}
	})

	ginkgo.It("requires an unambiguous mount when the image has no working directory", func() {
		repos := []workspace.Repo{{Name: "shop", Path: "/work/shop"}, {Name: "api", Path: "/work/api"}}
		service := compose.Service{Image: "nginx", Mounts: []compose.Mount{
			{Source: "/etc/localtime", Target: "/etc/localtime"},
			{Source: "/work/shop/public", Target: "/usr/share/nginx/html"},
			{Source: "/work/shop/config", Target: "/etc/nginx/conf.d"},
		}}
		Expect(Candidate(service, repos)).To(Equal([]string{"shop"}))
		service.Mounts = append(service.Mounts, compose.Mount{Source: "/work/api", Target: "/api"})
		Expect(Candidate(service, repos)).To(BeEmpty())
	})

	ginkgo.It("chooses the repository at the working directory", func() {
		root := filepath.Join(string(filepath.Separator), "sr")
		repos := []workspace.Repo{
			{Name: "docker-development-environment", Path: filepath.Join(root, "docker-development-environment")},
			{Name: "go-application-standards", Path: filepath.Join(root, "go-application-standards")},
			{Name: "accounts", Path: filepath.Join(root, "accounts")},
		}
		dde := filepath.Join(root, "docker-development-environment")
		admin := compose.Service{
			Name:       "admin-backend",
			Context:    filepath.Join(dde, "accounts-admin"),
			WorkingDir: "/opt/accounts/admin",
			Mounts: []compose.Mount{
				{Source: filepath.Join(root, "go-application-standards"), Target: "/opt/go-application-standards"},
				{Source: filepath.Join(root, "accounts", "admin"), Target: "/opt/accounts/admin"},
				{Source: filepath.Join(root, "accounts"), Target: "/opt/accounts"},
				{Source: filepath.Join(dde, "accounts-admin"), Target: "/opt/dev-config"},
			},
		}
		Expect(Candidate(admin, repos)).To(Equal([]string{"accounts"}))

		built := compose.Service{Name: "tool", Context: filepath.Join(dde, "tool"), WorkingDir: "/srv", Mounts: []compose.Mount{{Source: filepath.Join(root, "accounts"), Target: "/opt/accounts"}}}
		Expect(Candidate(built, repos)).To(Equal([]string{"docker-development-environment"}))

		image := compose.Service{Name: "cache", Image: "redis:7"}
		Expect(Candidate(image, repos)).To(BeEmpty())
	})
})
