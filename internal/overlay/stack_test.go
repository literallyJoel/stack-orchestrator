package overlay

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func mustJSON(t testing.TB, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	Expect(err).NotTo(HaveOccurred())
	return b
}

var _ = ginkgo.Describe("Overlay Compose files", func() {
	ginkgo.It("substitute files from overlay repositories", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}}
		stack := config.Stack{ComposeFiles: []string{filepath.Join(root, "alpha", "compose.yml"), filepath.Join(root, "beta", "extra.yml")}}
		Expect(os.WriteFile(filepath.Join(root, "alpha", ".env"), []byte("X=1\n"), 0o600)).To(Succeed())

		got, err := PrepareOverlay(context.Background(), root, stack, o)
		Expect(err).NotTo(HaveOccurred())
		want := []string{WorktreePath(root, "login", "alpha") + "/compose.yml", filepath.Join(root, "beta", "extra.yml")}
		Expect(got.Files).To(Equal(want))
		Expect(got.EnvFile).To(Equal(filepath.Join(root, "alpha", ".env")))
		Expect(stack.ComposeFiles[0]).To(Equal(filepath.Join(root, "alpha", "compose.yml")), "the base stack must not be modified")
	})

	ginkgo.It("leave projects unchanged when no files are mapped", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}}
		stack := config.Stack{ComposeFiles: []string{filepath.Join(root, "beta", "compose.yml")}}
		got, err := PrepareOverlay(context.Background(), root, stack, o)
		Expect(err).NotTo(HaveOccurred())
		if want := BaseProject(stack); !reflect.DeepEqual(got, want) {
			ginkgo.Fail(fmt.Sprintf("got %+v, want %+v", got, want))
		}
	})

	ginkgo.It("reject a later substitution when the first file is unchanged", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}}
		stack := config.Stack{ComposeFiles: []string{
			filepath.Join(root, "beta", "compose.yml"),
			filepath.Join(root, "alpha", "compose.yml"),
		}}
		Expect(PrepareOverlay(context.Background(), root, stack, o)).Error().To(HaveOccurred(), "a worktree file after a main-checkout first file must be refused")
	})

	ginkgo.It("ignore worktree path differences when detecting changed services", func() {
		t := ginkgo.GinkgoTB()
		root := filepath.Join(t.TempDir(), `double"quote`)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}}
		wt := WorktreePath(root, "login", "alpha")
		base := mustJSON(t, map[string]any{"services": map[string]any{
			"web":      map[string]any{"build": map[string]any{"context": filepath.Join(root, "alpha")}},
			"cache":    map[string]any{"image": "redis:7"},
			"neighbor": map[string]any{"build": map[string]any{"context": filepath.Join(root, "alpha-old")}},
			"db":       map[string]any{"image": "mysql:8.0", "environment": map[string]any{"A": "1"}},
		}})
		overlay := mustJSON(t, map[string]any{"services": map[string]any{
			"web":      map[string]any{"build": map[string]any{"context": wt}},
			"cache":    map[string]any{"image": "redis:7"},
			"db":       map[string]any{"image": "mysql:8.0", "environment": map[string]any{"A": "2"}},
			"branchy":  map[string]any{"image": "alpine"},
			"neighbor": map[string]any{"build": map[string]any{"context": wt + "-old"}},
		}})
		p, err := compare(base, overlay, root, o)
		Expect(err).NotTo(HaveOccurred())
		want := []string{"branchy", "db", "neighbor"}
		Expect(p.changed).To(Equal(want))
	})
})
