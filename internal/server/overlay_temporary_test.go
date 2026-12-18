package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// temporarySetup is a workspace with a permanent overlay, "kept", on alpha's
// feature/b, running now, and branches feature/a on alpha and feature/c on beta.
func temporarySetup(t testing.TB) (*Deps, *OverlayService, string) {
	t.Helper()
	d, root := fakeWorkspace(t, config.Overlay{ID: "kept", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/b"}}})
	alpha, beta := gittest.NewRepo(t, root, "alpha"), gittest.NewRepo(t, root, "beta")
	for _, b := range []string{"feature/a", "feature/b"} {
		gittest.Run(t, alpha, "branch", b)
	}
	gittest.Run(t, beta, "branch", "feature/c")
	overlays := &OverlayService{d: d}
	info, err := overlays.Use("kept")
	Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
	return d, overlays, root
}

func startTemporary(t testing.TB, d *Deps, overlays *OverlayService, repos ...config.OverlayRepo) string {
	t.Helper()
	info, err := overlays.StartTemporary("", repos, nil)
	Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
	_, set, err := d.settings()
	Expect(err).NotTo(HaveOccurred())
	Expect(set.ActiveOverlayID).NotTo(BeEmpty())
	return set.ActiveOverlayID
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// endedItems are the activity items that say a temporary overlay ended.
func endedItems(d *Deps) []activity.Item {
	var out []activity.Item
	for _, it := range d.activity.Recent(activity.MaxLimit) {
		if it.Kind == activity.TemporaryEnded {
			out = append(out, it)
		}
	}
	return out
}

var _ = ginkgo.Describe("Temporary overlays", func() {
	ginkgo.It("run from isolated worktrees and return to the previous selection", func() {
		t := ginkgo.GinkgoTB()
		d, overlays, root := temporarySetup(t)
		id := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"}, config.OverlayRepo{Repo: "beta", Branch: "feature/c"})
		Expect(id).To(Equal("temp-feature--a-and-1-more"))
		set, _ := config.LoadSettings(root)
		o, _ := set.FindOverlay(id)
		Expect(o.Temporary).NotTo(BeNil())
		Expect(o.Temporary.ReturnTo).To(Equal("kept"))
		for _, repo := range []string{"alpha", "beta"} {
			Expect(exists(overlay.WorktreePath(root, id, repo))).To(BeTrue())
		}
		view, err := (&SettingsService{d: d}).Get()
		Expect(err).NotTo(HaveOccurred())
		for _, o := range view.Overlays {
			if o.ID == id && (!o.Temporary || o.ReturnTo != "kept") {
				ginkgo.Fail(fmt.Sprintf("summary = %+v", o))
			}
		}

		d.activity = activity.New()
		info, err := overlays.EndTemporary(id, workspace.RemoveClean, nil)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		if ended := endedItems(d); len(ended) != 1 || ended[0].Message != "Ended temporary overlay "+id+" and switched back to overlay kept" || ended[0].Stack == "" {
			ginkgo.Fail(fmt.Sprintf("activity = %+v", ended))
		}
		set, _ = config.LoadSettings(root)
		Expect(set.ActiveOverlayID).To(Equal("kept"))
		if _, ok := set.LookupOverlay(id); ok {
			ginkgo.Fail("the temporary overlay's definition is still saved")
		}
		if _, ok := set.Previous("local"); ok && set.PreviousRun.OverlayID == id {
			ginkgo.Fail(fmt.Sprintf("the run switcher would offer %s back", id))
		}
		Expect(exists(overlay.Dir(root, id))).To(BeFalse(), "the temporary overlay's folder is still on disk")
		// What was there before is untouched: the other overlay's worktree, the
		// main checkouts and the branches.
		Expect(exists(overlay.WorktreePath(root, "kept", "alpha"))).To(BeTrue(), "the other overlay's worktree was removed")
		Expect(gittest.Run(t, filepath.Join(root, "alpha"), "branch", "--list", "feature/a")).To(ContainSubstring("feature/a"), "the branch was deleted with the worktree")
		Expect(gittest.Run(t, filepath.Join(root, "alpha"), "status", "--porcelain")).To(Equal(""))
	})

	ginkgo.It("wait for a decision before discarding local changes", func() {
		t := ginkgo.GinkgoTB()
		d, overlays, root := temporarySetup(t)
		id := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})
		dir := overlay.WorktreePath(root, id, "alpha")
		gittest.Write(t, dir, "scratch.txt", "demo")

		removals, err := overlays.PreviewTemporaryEnd(id)
		Expect(err).NotTo(HaveOccurred())
		Expect(removals).To(HaveLen(1))
		Expect(removals[0].Untracked).To(HaveLen(1))
		Expect(overlays.EndTemporary(id, workspace.RemoveClean, nil)).Error().To(HaveOccurred(), "ending a temporary overlay with local changes needed no choice")
		Expect(overlays.EndTemporary(id, workspace.DiscardAndRemove, map[string]string{removals[0].Path: "stale"})).Error().To(HaveOccurred(), "discarding without a current review was allowed")
		// Nothing changed: it still runs, and the file is there.
		set, _ := config.LoadSettings(root)
		Expect(set.ActiveOverlayID).To(Equal(id))
		Expect(exists(filepath.Join(dir, "scratch.txt"))).To(BeTrue())

		info, err := overlays.EndTemporary(id, workspace.StashAndRemove, map[string]string{removals[0].Path: removals[0].ReviewID})
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		Expect(exists(dir)).To(BeFalse(), "the worktree is still there")
		Expect(gittest.Run(t, filepath.Join(root, "alpha"), "stash", "list")).NotTo(BeEmpty())
		set, _ = config.LoadSettings(root)
		Expect(set.ActiveOverlayID).To(Equal("kept"))
	})

	ginkgo.It("remove clean worktrees on switch and retain dirty ones", func() {
		t := ginkgo.GinkgoTB()
		d, overlays, root := temporarySetup(t)
		id := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})
		info, err := overlays.Use("")
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, _ := config.LoadSettings(root)
		if _, ok := set.LookupOverlay(id); ok || exists(overlay.Dir(root, id)) || set.ActiveOverlayID != "" {
			ginkgo.Fail(fmt.Sprintf("a clean temporary overlay was not cleaned up: active %q, overlays %+v", set.ActiveOverlayID, set.Overlays))
		}

		// The same branch again takes the same name, since the first is gone.
		Expect(startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})).To(Equal(id))
		gittest.Write(t, overlay.WorktreePath(root, id, "alpha"), "notes.md", "show this")
		info, err = overlays.Use("kept")
		done := waitJob(t, d, info, err)
		Expect(done.Status).To(Equal(jobs.Succeeded))
		set, _ = config.LoadSettings(root)
		o, ok := set.LookupOverlay(id)
		Expect(ok).To(BeTrue())
		Expect(o.Temporary).NotTo(BeNil())
		Expect(set.ActiveOverlayID).To(Equal("kept"))
		Expect(exists(filepath.Join(overlay.WorktreePath(root, id, "alpha"), "notes.md"))).To(BeTrue(), "the uncommitted file is gone")
		output, err := d.Jobs.Output(done.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Join(output, "\n")).To(ContainSubstring("was kept"))
		// It can still be ended later, and then the run is not changed.
		info, err = overlays.EndTemporary(id, workspace.DiscardAndRemove, nil)
		if err == nil {
			waitJob(t, d, info, nil)
			ginkgo.Fail("discarding needs a review of the files")
		}
		removals, err := overlays.PreviewTemporaryEnd(id)
		Expect(err).NotTo(HaveOccurred())
		info, err = overlays.EndTemporary(id, workspace.DiscardAndRemove, map[string]string{removals[0].Path: removals[0].ReviewID})
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, _ = config.LoadSettings(root)
		if _, ok := set.LookupOverlay(id); ok || set.ActiveOverlayID != "kept" {
			ginkgo.Fail(fmt.Sprintf("after ending later: active %q, overlays %+v", set.ActiveOverlayID, set.Overlays))
		}
	})

	ginkgo.It("return to main when there was no previous selection", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		alpha := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, alpha, "branch", "feature/a")
		overlays := &OverlayService{d: d}
		id := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})
		d.activity = activity.New()
		info, err := overlays.EndTemporary(id, workspace.RemoveClean, nil)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		if ended := endedItems(d); len(ended) != 1 || ended[0].Message != "Ended temporary overlay "+id+" and went back to the main checkouts" {
			ginkgo.Fail(fmt.Sprintf("activity = %+v", ended))
		}
		set, _ := config.LoadSettings(root)
		Expect(set.ActiveOverlayID).To(Equal(""))
		Expect(set.Overlays).To(BeEmpty())
		Expect(exists(overlay.Dir(root, id))).To(BeFalse())
	})

	ginkgo.It("fall back to main when the previous overlay was deleted", func() {
		t := ginkgo.GinkgoTB()
		d, overlays, root := temporarySetup(t)
		id := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})
		Expect(overlays.Delete("kept")).To(Succeed())
		info, err := overlays.EndTemporary(id, workspace.RemoveClean, nil)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.ActiveOverlayID).To(Equal(""))
		Expect(set.Overlays).To(BeEmpty())
		Expect(exists(overlay.Dir(root, id))).To(BeFalse())
	})

	ginkgo.It("reject configurations that cannot be previewed", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		gittest.NewRepo(t, root, "alpha")
		overlays := &OverlayService{d: d}
		for name, repos := range map[string][]config.OverlayRepo{
			"no repos":       nil,
			"missing branch": {{Repo: "alpha", Branch: "feature/none"}},
			"unknown repo":   {{Repo: "gamma", Branch: "main"}},
			"repeated repo":  {{Repo: "alpha", Branch: "main"}, {Repo: "alpha", Branch: "main"}},
			"bad branch":     {{Repo: "alpha", Branch: "-x"}},
		} {
			Expect(overlays.StartTemporary("", repos, nil)).Error().To(HaveOccurred(), "%s: a temporary overlay started", name)
		}
		if set, _ := config.LoadSettings(root); len(set.Overlays) != 0 {
			ginkgo.Fail(fmt.Sprintf("a refused temporary overlay left an overlay: %+v", set.Overlays))
		}
		Expect(overlays.EndTemporary("nope", workspace.RemoveClean, nil)).Error().To(HaveOccurred(), "ended a temporary overlay that does not exist")
	})

	ginkgo.It("clean up failed starts or report what remains", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		alpha := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, alpha, "branch", "feature/a")
		// A leftover folder from an earlier temporary overlay makes the first name taken.
		Expect(os.MkdirAll(overlay.Dir(root, "temp-feature--a"), 0o700)).To(Succeed())
		overlays := &OverlayService{d: d}
		id := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})
		Expect(id).To(Equal("temp-feature--a-2"))
		Expect(exists(overlay.Dir(root, "temp-feature--a"))).To(BeTrue(), "the folder that was already there was removed")

		// Activation fails when the stack has no compose files; the new overlay and
		// its worktrees must not be left behind.
		info, err := overlays.EndTemporary(id, workspace.RemoveClean, nil)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			st, _ := set.FindStack("local")
			st.ComposeFiles = nil
			set.PutStack(st)
			return nil
		})).To(Succeed())
		info, err = overlays.StartTemporary("", []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}, nil)
		done := waitJob(t, d, info, err)
		Expect(done.Status).To(Equal(jobs.Failed))
		Expect(done.Error).To(ContainSubstring("nothing was left behind"))
		set, _ := config.LoadSettings(root)
		Expect(set.Overlays).To(BeEmpty())
		Expect(set.ActiveOverlayID).To(Equal(""))
		if entries, _ := os.ReadDir(filepath.Join(root, overlay.WorktreeDirName)); len(entries) != 1 || entries[0].Name() != "temp-feature--a" {
			ginkgo.Fail(fmt.Sprintf("worktree folders left: %v", entries))
		}
	})

	ginkgo.It("become ordinary overlays when kept", func() {
		t := ginkgo.GinkgoTB()
		d, overlays, root := temporarySetup(t)
		id := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})
		Expect(overlays.KeepTemporary("kept")).To(HaveOccurred(), "kept an overlay that was never a temporary overlay")
		Expect(overlays.KeepTemporary(id)).To(Succeed())
		Expect(overlays.EndTemporary(id, workspace.RemoveClean, nil)).Error().To(HaveOccurred(), "ended an overlay that was kept")
		info, err := overlays.Use("kept")
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, _ := config.LoadSettings(root)
		if o, ok := set.LookupOverlay(id); !ok || o.Temporary != nil || !exists(overlay.WorktreePath(root, id, "alpha")) {
			ginkgo.Fail(fmt.Sprintf("a kept overlay was cleaned up: %+v, %v", o, ok))
		}
		Expect(set.Overlays).To(HaveLen(2))
	})

	ginkgo.It("preserve the configured name, environment and steps", func() {
		t := ginkgo.GinkgoTB()
		d, overlays, root := temporarySetup(t)
		repos := []config.OverlayRepo{{
			Repo: "alpha", Branch: "feature/a",
			Pre:  config.Steps{{Name: "marker", Run: "touch pre-ran"}},
			Post: config.Steps{{Run: "touch post-ran"}},
		}}
		info, err := overlays.StartTemporary("Demo For Sam", repos, map[string]string{"MODE": "demo"})
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, _ := config.LoadSettings(root)
		o, ok := set.LookupOverlay("demo-for-sam")
		Expect(ok).To(BeTrue())
		Expect(o.Temporary).NotTo(BeNil())
		Expect(o.Temporary.ReturnTo).To(Equal("kept"))
		Expect(o.Env["MODE"]).To(Equal("demo"))
		Expect(o.Repos[0].Pre).To(HaveLen(1))
		Expect(o.Repos[0].Post).To(HaveLen(1))
		for _, marker := range []string{"pre-ran", "post-ran"} {
			Expect(exists(filepath.Join(overlay.WorktreePath(root, o.ID, "alpha"), marker))).To(BeTrue())
		}
		// A name that is taken is refused rather than numbered.
		Expect(overlays.StartTemporary("demo for sam", repos, nil)).Error().To(HaveOccurred(), "a second overlay took a name that was in use")
		Expect(overlays.StartTemporary("x", repos, map[string]string{"BAD NAME": "1"})).Error().To(HaveOccurred(), "an invalid env name was accepted")
	})

	ginkgo.It("retain the original return target across replacements", func() {
		t := ginkgo.GinkgoTB()
		d, overlays, root := temporarySetup(t)
		first := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})
		second := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "beta", Branch: "feature/c"})
		set, _ := config.LoadSettings(root)
		if _, ok := set.LookupOverlay(first); ok || exists(overlay.Dir(root, first)) {
			ginkgo.Fail(fmt.Sprintf("the first temporary overlay was not ended: %+v", set.Overlays))
		}
		o, _ := set.LookupOverlay(second)
		Expect(o.Temporary).NotTo(BeNil())
		Expect(o.Temporary.ReturnTo).To(Equal("kept"))
		info, err := overlays.EndTemporary(second, workspace.RemoveClean, nil)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		if set, _ = config.LoadSettings(root); set.ActiveOverlayID != "kept" {
			ginkgo.Fail(fmt.Sprintf("active = %q, want kept", set.ActiveOverlayID))
		}
	})

	ginkgo.It("remember where to return when reactivating a leftover overlay", func() {
		t := ginkgo.GinkgoTB()
		d, overlays, root := temporarySetup(t)
		id := startTemporary(t, d, overlays, config.OverlayRepo{Repo: "alpha", Branch: "feature/a"})
		gittest.Write(t, overlay.WorktreePath(root, id, "alpha"), "notes.md", "keep me")
		// Switching away leaves it behind because of the uncommitted file.
		info, err := overlays.Use("")
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		info, err = overlays.Use(id)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, _ := config.LoadSettings(root)
		// The run before was the main checkouts, not "kept" as when it first started.
		if o, _ := set.LookupOverlay(id); o.Temporary == nil || o.Temporary.ReturnTo != "" {
			ginkgo.Fail(fmt.Sprintf("temporary = %+v, want a return to the main checkouts", o.Temporary))
		}
	})

	ginkgo.It("allow agents to start and end a run", func() {
		t := ginkgo.GinkgoTB()
		d, _, root := temporarySetup(t)
		agent := newAgentTools(d, nil)
		type started struct {
			Job jobs.Info `json:"job"`
			ID  string    `json:"id"`
		}
		result, err := callTool[started](t, agent, "temporary_overlay_start", map[string]any{
			"repos": []any{map[string]any{"repo": "alpha", "branch": "feature/a", "pre": []any{map[string]any{"run": "touch ready"}}}},
			"env":   map[string]any{"DEMO": "1"},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(result.ID).To(Equal("temp-feature--a"))
		Expect(waitJob(t, d, result.Job, nil).Status).To(Equal(jobs.Succeeded))
		set, _ := config.LoadSettings(root)
		o, _ := set.LookupOverlay(result.ID)
		Expect(set.ActiveOverlayID).To(Equal(result.ID))
		Expect(o.Temporary).NotTo(BeNil())
		Expect(o.Env["DEMO"]).To(Equal("1"))
		Expect(exists(filepath.Join(overlay.WorktreePath(root, result.ID, "alpha"), "ready"))).To(BeTrue())

		// Ending never discards: changes in a worktree block it, whichever way it is named.
		worktree := overlay.WorktreePath(root, result.ID, "alpha")
		gittest.Write(t, worktree, "notes.md", "unsaved")
		Expect(callTool[startedJob](t, agent, "temporary_overlay_end", nil)).Error().To(HaveOccurred(), "an agent ended a temporary overlay that had uncommitted changes")
		for _, leftover := range []string{"notes.md", "ready"} {
			Expect(os.Remove(filepath.Join(worktree, leftover))).To(Succeed())
		}
		ended, err := callTool[startedJob](t, agent, "temporary_overlay_end", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(waitJob(t, d, ended.Job, nil).Status).To(Equal(jobs.Succeeded))
		if set, _ = config.LoadSettings(root); set.ActiveOverlayID != "kept" || len(set.Overlays) != 1 {
			ginkgo.Fail(fmt.Sprintf("after ending: active %q, overlays %+v", set.ActiveOverlayID, set.Overlays))
		}
		Expect(callTool[startedJob](t, agent, "temporary_overlay_end", nil)).Error().To(HaveOccurred(), "ended a temporary overlay when none was running")
		Expect(callTool[startedJob](t, agent, "temporary_overlay_end", map[string]any{"id": "kept"})).Error().To(HaveOccurred(), "an agent ended an overlay that is not temporary")
	})

	// The plugins hear who made a temporary overlay, as for any other, so the
	// agents plugin can name the agent that started one.
	ginkgo.It("notify plugins of the creator", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		d, _, _ := temporarySetup(t)
		var mu sync.Mutex
		var created []coreapi.OverlayCreated
		emit := d.Emit
		d.Emit = func(name string, data any) {
			if c, ok := data.(coreapi.OverlayCreated); ok && name == coreapi.OverlayCreatedEvent {
				mu.Lock()
				created = append(created, c)
				mu.Unlock()
			}
			if emit != nil {
				emit(name, data)
			}
		}
		ctx := identity.WithCaller(specCtx, identity.Agent("claude-code"))
		type started struct {
			Job jobs.Info `json:"job"`
			ID  string    `json:"id"`
		}
		args := map[string]any{"repos": []any{map[string]any{"repo": "alpha", "branch": "feature/a"}}}
		result, err := callToolAs[started](t, ctx, newAgentTools(d, nil), "temporary_overlay_start", args)
		Expect(err).NotTo(HaveOccurred())
		Expect(waitJob(t, d, result.Job, nil).Status).To(Equal(jobs.Succeeded))
		mu.Lock()
		defer mu.Unlock()
		if want := (coreapi.OverlayCreated{ID: result.ID, Caller: identity.Agent("claude-code")}); len(created) != 1 || created[0] != want {
			ginkgo.Fail(fmt.Sprintf("overlay.created events %+v, want one %+v", created, want))
		}
	})
})
