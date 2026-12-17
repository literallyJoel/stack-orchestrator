package strategy

import (
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Rollout requirements", func() {
	ginkgo.It("identify missing service capabilities", func() {
		req := manifest.Requirements{Healthcheck: true, Label: "traefik.enable"}
		for _, tt := range []struct {
			service compose.Service
			want    []string
		}{
			{compose.Service{}, []string{"a health check", "the label traefik.enable"}},
			{compose.Service{Healthcheck: true, Labels: map[string]string{"traefik.enable": "true"}}, []string{}},
			{compose.Service{Healthcheck: true, Labels: map[string]string{"traefik.http.routers.web.rule": "Host(`a`)"}}, []string{"the label traefik.enable"}},
		} {
			if got := Missing(req, tt.service); !slices.Equal(got, tt.want) {
				ginkgo.Fail(fmt.Sprintf("Missing(%+v) = %q, want %q", tt.service, got, tt.want))
			}
		}
		Expect(Missing(manifest.Requirements{}, compose.Service{})).To(BeEmpty())
	})
})
