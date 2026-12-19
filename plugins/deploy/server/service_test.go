package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/plugintest"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/stackstate"
	plugin "github.com/literallyJoel/stack-orchestrator/plugins/deploy"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func testService(t testing.TB) (*Service, func(string)) {
	t.Helper()
	p := plugin.Manifest.New()
	setWorkspace := plugintest.Isolate(t, p)
	setWorkspace("/first")
	return &Service{
		p:       p,
		history: &history{path: filepath.Join(p.DataDir(), "history.json")},
		running: map[string]Rollout{},
	}, setWorkspace
}

var _ = ginkgo.Describe("Deployment state", func() {
	ginkgo.It("keeps the last success visible during retry", func() {
		t := ginkgo.GinkgoTB()
		s, _ := testService(t)
		s.running[stackstate.Key("/first", "api")] = Rollout{Job: "retry", Status: running}
		for _, r := range []Rollout{
			{Stack: "api", Job: "old", Status: succeeded},
			{Stack: "api", Job: "current", Status: succeeded},
			{Stack: "api", Job: "failure", Status: failed},
			{Stack: "other", Job: "unrelated", Status: succeeded},
		} {
			Expect(s.history.add(stackstate.Key("/first", r.Stack), record{Rollout: r})).To(Succeed())
		}
		st, err := s.Status("api")
		Expect(err).NotTo(HaveOccurred())
		Expect(st.Current).NotTo(BeNil())
		Expect(st.Current.Job).To(Equal("current"))
		Expect(st.Running).NotTo(BeNil())
		Expect(st.Running.Job).To(Equal("retry"))
		past, err := s.History("api")
		Expect(err).NotTo(HaveOccurred())
		Expect(past).To(HaveLen(3))
		Expect(past[0].Job).To(Equal("failure"))
	})

	ginkgo.It("prevents rollback to images from an older success", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		s, _ := testService(t)
		for _, r := range []Rollout{
			{Stack: "api", Status: succeeded, Previous: map[string]string{"api": "old"}},
			{Stack: "api", Status: succeeded},
			{Stack: "api", Status: failed},
		} {
			Expect(s.history.add(stackstate.Key("/first", r.Stack), record{Rollout: r})).To(Succeed())
		}
		Expect(s.Rollback(ctx, "api")).Error().To(HaveOccurred(), "used images from a superseded deployment")
	})

	ginkgo.It("scopes history and rollback to the original workspace", func() {
		t := ginkgo.GinkgoTB()
		s, setWorkspace := testService(t)
		r := Rollout{Stack: "api", Status: succeeded, Ref: "v2", Previous: map[string]string{"api": "old"}}
		Expect(s.history.add("api", record{Rollout: r})).To(Succeed())
		Expect(s.history.upgrade(s.p.AppDir())).To(Succeed())
		for _, root := range []string{"/second", "/first"} {
			setWorkspace(root)
			Expect(s.history.upgrade(s.p.AppDir())).To(Succeed())
			st, err := s.Status("api")
			Expect(err).NotTo(HaveOccurred())
			if root == "/first" {
				Expect(st.Current).NotTo(BeNil())
				Expect(st.Current.Ref).To(Equal("v2"))
				Expect(st.Current.Previous["api"]).To(Equal("old"))
			} else if st.Current != nil {
				ginkgo.Fail(fmt.Sprintf("other workspace got the first deployment: %+v", st.Current))
			}
		}
	})

	ginkgo.It("names only images restored during rollback", func() {
		past := attempts{
			{Rollout: Rollout{Ref: "v3", Status: succeeded, Previous: map[string]string{"api": "rebuilt"}}},
			{Rollout: Rollout{Ref: "v2", Status: succeeded}, Images: map[string]string{"api": "second"}},
		}
		if _, previous := past.successes(); previous != nil {
			ginkgo.Fail(fmt.Sprintf("attributed a manual build to %s", previous.Ref))
		}
		past[0].Previous["api"] = "second"
		if _, previous := past.successes(); previous == nil || previous.Ref != "v2" {
			ginkgo.Fail(fmt.Sprintf("matching images should identify v2, got %+v", previous))
		}
	})
})
