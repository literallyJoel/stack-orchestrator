package host

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// withPoint starts the fake plugin, which contributes owner.point with
// ^1.0.0, beside a running "owner" that defines the point with kind and
// version and a running "other" that contributes it too. It returns a context
// for the owner's calls.
func withPoint(t testing.TB, kind, version string) (*harness, context.Context) {
	t.Helper()
	h := newHarness(t, "ok")
	h.Start()
	h.expect(t, Starting, Running)
	h.setLive("owner", &live{m: &manifest.Manifest{ID: "owner",
		ExtensionPoints: []manifest.ExtensionPoint{{Name: "owner.point", Kind: kind, Version: version}}}})
	h.setLive("other", &live{m: &manifest.Manifest{ID: "other",
		Contributes: []manifest.Contribution{{Point: "owner.point", Version: ">=1.0.0"}}}})
	return h, identity.WithCaller(t.Context(), identity.Plugin("owner"))
}

func echo(h *harness, ctx context.Context, plugin string) (json.RawMessage, error) {
	return h.callContributor(ctx, plugin, "owner.point.Echo", []json.RawMessage{json.RawMessage(`"hi"`)})
}

var _ = ginkgo.Describe("Extension points", func() {
	ginkgo.It("include every additive contributor", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h, owner := withPoint(t, "additive", "1.2.0")

		if got, err := h.contributors(owner, "owner.point"); err != nil || !slices.Equal(got, []string{"fake", "other"}) {
			ginkgo.Fail(fmt.Sprintf("contributors = %v, %v", got, err))
		}
		if got, err := echo(h, owner, "fake"); err != nil || string(got) != `"hi"` {
			ginkgo.Fail(fmt.Sprintf("owner.point.Echo = %s, %v", got, err))
		}
		// Only the owner reaches a point's contributors.
		notOwner := identity.WithCaller(ctx, identity.Plugin("other"))
		if _, err := h.contributors(notOwner, "owner.point"); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("contributors for another plugin: %v", err))
		}
		if _, err := echo(h, notOwner, "fake"); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("a call from another plugin: %v", err))
		}
	})

	ginkgo.It("exclude incompatible contributors", func() {
		t := ginkgo.GinkgoTB()
		h, owner := withPoint(t, "additive", "2.0.0")

		if got, err := h.contributors(owner, "owner.point"); err != nil || !slices.Equal(got, []string{"other"}) {
			ginkgo.Fail(fmt.Sprintf("contributors = %v, %v", got, err))
		}
		if _, err := echo(h, owner, "fake"); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("a call to a contributor that needs ^1.0.0: %v", err))
		}
	})

	ginkgo.It("use only the selected contributor for an exclusive point", func() {
		t := ginkgo.GinkgoTB()
		h, owner := withPoint(t, "exclusive", "1.0.0")

		// With nothing picked, no contributor takes part and the owner's default applies.
		if got, err := h.contributors(owner, "owner.point"); err != nil || len(got) != 0 {
			ginkgo.Fail(fmt.Sprintf("contributors with no pick = %v, %v", got, err))
		}
		if _, err := echo(h, owner, "fake"); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("a call with no pick: %v", err))
		}

		h.picked["owner.point"] = "fake"
		if got, err := h.contributors(owner, "owner.point"); err != nil || !slices.Equal(got, []string{"fake"}) {
			ginkgo.Fail(fmt.Sprintf("contributors = %v, %v", got, err))
		}
		if got, err := echo(h, owner, "fake"); err != nil || string(got) != `"hi"` {
			ginkgo.Fail(fmt.Sprintf("a call to the pick = %s, %v", got, err))
		}
		if _, err := echo(h, owner, "other"); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("a call to a contributor not picked: %v", err))
		}

		// A pick that is not running is an error, not a silent fall back.
		h.picked["owner.point"] = "gone"
		if got, err := h.contributors(owner, "owner.point"); err == nil {
			ginkgo.Fail(fmt.Sprintf("contributors with a missing pick = %v", got))
		}
	})

	ginkgo.It("identify dependents affected by removal", func() {
		t3 := &manifest.Manifest{ID: "t3",
			Dependencies: manifest.Dependencies{Required: []manifest.Dependency{{ID: "handoff"}}},
			Contributes: []manifest.Contribution{
				{Point: "handoff.provider", Version: "^0.1.0"},
				{Point: "agents.tool", Version: "^1.0.0"},
			},
			UI: &manifest.UI{Placements: []manifest.Placement{
				{ID: "options", Slot: "handoff.providerOptions"},
				{ID: "badge", Slot: "overlay.badges"},
			}},
		}
		mcp := &manifest.Manifest{ID: "mcp", Dependencies: manifest.Dependencies{Optional: []manifest.Dependency{{ID: "handoff"}}}}
		unrelated := &manifest.Manifest{ID: "deploy"}

		got := Dependents("handoff", []*manifest.Manifest{t3, unrelated, mcp})
		want := []Dependent{
			{Plugin: "mcp", Required: false, Contributions: []string{}},
			{Plugin: "t3", Required: true, Contributions: []string{"handoff.provider", "handoff.providerOptions"}},
		}
		Expect(got).To(Equal(want))
	})
})
