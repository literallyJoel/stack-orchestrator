package config

import (
	"encoding/json"
	"strings"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func sharedFeature() Overlay {
	return Overlay{
		ID:          "checkout-v2",
		Activation:  &OverlayActivation{Generation: "local-generation", Services: []string{"api"}},
		Env:         map[string]string{"PRIVATE_ENV_NAME": "private-env-value"},
		Annotations: map[string]json.RawMessage{"t3.thread": json.RawMessage(`"private-thread"`)},
		Temporary:   &TemporaryOverlay{ReturnTo: "private-return"},
		Repos: []OverlayRepo{
			{Repo: "api", Branch: "feat/checkout", Pre: Steps{{Name: "Install", Run: "npm ci"}}},
			{Repo: "scratch", Branch: "feat/checkout", Post: Steps{{Run: "./seed.sh"}}},
		},
	}
}

var _ = ginkgo.Describe("Overlay sharing", func() {
	ginkgo.It("exports only branch identifiers", func() {
		origins := map[string]string{"api": "git@github.com:acme/api.git"}
		for _, includeSteps := range []bool{false, true} {
			text, err := ShareOverlay(sharedFeature(), origins, includeSteps)
			Expect(err).NotTo(HaveOccurred())
			for _, private := range []string{"PRIVATE_ENV_NAME", "private-env-value", "private-thread", "private-return", "local-generation", `"env"`, "temporary"} {
				Expect(text).NotTo(ContainSubstring(private))
			}
			Expect(strings.Contains(text, "npm ci")).To(Equal(includeSteps))
		}
	})

	ginkgo.It("reads a shared overlay from a chat message", func() {
		text, err := ShareOverlay(sharedFeature(), map[string]string{"api": "git@github.com:acme/api.git"}, true)
		Expect(err).NotTo(HaveOccurred())
		got, err := ParseOverlayShare("Can you review this?\n```json\n" + text + "\n```\n")
		Expect(err).NotTo(HaveOccurred())
		want := SharedOverlay{Name: "checkout-v2", Repos: []SharedRepo{
			{Origin: "git@github.com:acme/api.git", OverlayRepo: OverlayRepo{Repo: "api", Branch: "feat/checkout", Pre: Steps{{Name: "Install", Run: "npm ci"}}}},
			{OverlayRepo: OverlayRepo{Repo: "scratch", Branch: "feat/checkout", Post: Steps{{Run: "./seed.sh"}}}},
		}}
		Expect(got).To(Equal(want))
	})

	ginkgo.It("rejects data that cannot be imported", func() {
		for name, text := range map[string]string{
			"not JSON":          "feat/checkout in api and web",
			"settings export":   `{"version": 1, "stacks": [], "overlays": []}`,
			"negative version":  `{"stackOrchestratorOverlay": -1, "name": "x", "repos": [{"repo": "api", "branch": "b"}]}`,
			"newer version":     `{"stackOrchestratorOverlay": 2, "name": "x", "repos": [{"repo": "api", "branch": "b"}]}`,
			"no repos":          `{"stackOrchestratorOverlay": 1, "name": "x", "repos": []}`,
			"repo with no name": `{"stackOrchestratorOverlay": 1, "name": "x", "repos": [{"branch": "b"}]}`,
		} {
			Expect(ParseOverlayShare(text)).Error().To(HaveOccurred(), "%s: should be refused", name)
		}
	})
})
