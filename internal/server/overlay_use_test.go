package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeWorkspace saves a stack with no services and the named overlays, with a
// docker stub on PATH that accepts every Compose command.
func fakeWorkspace(t testing.TB, overlays ...config.Overlay) (*Deps, string) {
	t.Helper()
	root, app := t.TempDir(), t.TempDir()
	file := filepath.Join(root, "compose.yml")
	Expect(os.WriteFile(file, []byte("services: {}\n"), 0o600)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(root, "docker"), []byte("#!/bin/sh\ncase \" $* \" in *' config '*) echo '{\"services\":{}}';; esac\n"), 0o700)).To(Succeed())
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	Expect(config.WriteWorkspace(app, root)).To(Succeed())
	Expect(config.UpdateSettings(root, func(set *config.Settings) error {
		set.PutStack(config.Stack{ID: "local", ComposeFiles: []string{file}})
		set.ActiveStackID = "local"
		for _, o := range overlays {
			set.PutOverlay(o)
		}
		return nil
	})).To(Succeed())
	return &Deps{AppDir: app, Jobs: jobs.NewManager(nil)}, root
}

func waitJob(t testing.TB, d *Deps, info jobs.Info, err error) jobs.Info {
	t.Helper()
	Expect(err).NotTo(HaveOccurred())
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done, err := d.Jobs.Wait(ctx, info.ID)
	Expect(err).NotTo(HaveOccurred())
	return done
}

var _ = ginkgo.Describe("Switching checkouts", func() {
	ginkgo.It("keeps branch names at activation without recording overlay secrets or steps", func() {
		d := &Deps{activity: activity.New()}
		overlays := &OverlayService{d: d}
		target := config.Overlay{ID: "review", Env: map[string]string{"PASSWORD": "private"},
			Repos: []config.OverlayRepo{{Repo: "api", Branch: "fix"}}}
		overlays.noteSwitch("shop", nil, target, target.ID)
		target.Repos[0].Branch = "newer"
		overlays.noteSwitch("shop", &target, config.Overlay{}, "")
		items := d.activity.Recent(2)
		Expect(items[0].Branches).To(BeEmpty())
		Expect(items[1].Branches).To(Equal(map[string]string{"api": "fix"}))
		Expect(items[1].Message).NotTo(ContainSubstring("private"))
	})

	ginkgo.It("offers the previous selection after a switch", func() {
		t := ginkgo.GinkgoTB()
		d, _ := fakeWorkspace(t, config.Overlay{ID: "billing"}, config.Overlay{ID: "login"})
		overlays := &OverlayService{d: d}
		settings := &SettingsService{d: d}
		view := func() SettingsView {
			t.Helper()
			v, err := settings.Get()
			Expect(err).NotTo(HaveOccurred())
			return v
		}
		if v := view(); v.PreviousOverlayID != nil || len(v.Overlays) != 2 || v.Overlays[0].ID != "billing" {
			ginkgo.Fail(fmt.Sprintf("before any switch: %+v", v))
		}
		use := func(id string) {
			t.Helper()
			info, err := overlays.Use(id)
			Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		}
		use("login")
		v := view()
		Expect(v.ActiveOverlayID).To(Equal("login"))
		Expect(v.PreviousOverlayID).NotTo(BeNil())
		Expect(*v.PreviousOverlayID).To(Equal(""))
		Expect(v.Overlays[0].ID).To(Equal("login"))
		Expect(v.Overlays[0].LastActive).NotTo(BeNumerically("==", 0))
		use("")
		if v := view(); v.ActiveOverlayID != "" || v.PreviousOverlayID == nil || *v.PreviousOverlayID != "login" {
			ginkgo.Fail(fmt.Sprintf("after returning to the main checkouts: %+v", v))
		}
		Expect(overlays.Use("")).Error().To(HaveOccurred(), "switching to the main checkouts while already on them should fail")
	})

	ginkgo.It("switches to the main checkouts when bringing in a running overlay", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t, config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}})
		repo := gittest.NewRepo(t, root, "alpha")
		overlays := &OverlayService{d: d}
		info, err := overlays.Use("login")
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		info, err = overlays.BringIntoMain("login")
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.ActiveOverlayID).To(Equal(""))
		Expect(set.Overlays).To(BeEmpty())
		Expect(gittest.Run(t, repo, "branch", "--show-current")).To(Equal("feature/a"))

		info, err = overlays.Park("Later", []string{"alpha"})
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		if set, err := config.LoadSettings(root); err != nil || len(set.Overlays) != 1 || set.Overlays[0].ID != "later" {
			ginkgo.Fail(fmt.Sprintf("after parking: %+v, %v", set.Overlays, err))
		}
		Expect(overlays.Park("Later", []string{"alpha"})).Error().To(HaveOccurred(), "parking into an existing overlay was allowed")
	})

	ginkgo.It("orders tied overlays consistently", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t, config.Overlay{ID: "z"}, config.Overlay{ID: "b"}, config.Overlay{ID: "a"})
		Expect(config.UpdateSettings(root, func(s *config.Settings) error {
			s.OverlayLastActive = map[string]int64{"a": 100, "b": 100}
			return nil
		})).To(Succeed())
		summary, err := (&SettingsService{d: d}).Get()
		Expect(err).NotTo(HaveOccurred())
		list, err := (&OverlayService{d: d}).List()
		Expect(err).NotTo(HaveOccurred())
		Expect(list).To(HaveLen(3))
		Expect(summary.Overlays).To(HaveLen(3))
		for i, want := range []string{"a", "b", "z"} {
			Expect(list[i].ID).To(Equal(want))
			Expect(summary.Overlays[i].ID).To(Equal(want))
		}
	})

	ginkgo.It("rejects adoption during a concurrent switch", func() {
		t := ginkgo.GinkgoTB()
		d, _ := fakeWorkspace(t)
		err := d.overlays.change(func() error { return (&OverlayService{d: d}).Adopt("orphan") })
		Expect(err).To(MatchError(errRuntimeBusy))
	})

	ginkgo.It("prevents overwriting an existing or recoverable overlay", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		gittest.NewRepo(t, root, "api")
		service := &OverlayService{d: d}
		original := config.OverlayRepo{Repo: "api", Branch: "main"}
		other := config.OverlayRepo{Repo: "api", Branch: "work"}
		id, err := service.Save("", "My Feature", []config.OverlayRepo{original}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(id).To(Equal("my-feature"))
		Expect(service.Save("", "my-feature", []config.OverlayRepo{other}, nil)).Error().To(HaveOccurred(), "a second creation replaced an overlay with the same normalised ID")
		Expect(service.Save("my-feature", "", []config.OverlayRepo{original, other}, nil)).Error().To(HaveOccurred(), "saved two branches for one checkout")
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		if saved, ok := set.LookupOverlay("my-feature"); !ok || len(saved.Repos) != 1 || saved.Repos[0].Branch != "main" {
			ginkgo.Fail(fmt.Sprintf("the original overlay changed: %+v", saved))
		}
		if _, err := service.Save("my-feature", "", []config.OverlayRepo{other}, nil); err != nil {
			ginkgo.Fail(fmt.Sprintf("editing an existing overlay: %v", err))
		}
		Expect(os.MkdirAll(overlay.Dir(root, "leftover"), 0o700)).To(Succeed())
		Expect(service.Save("", "Leftover", []config.OverlayRepo{original}, nil)).Error().To(HaveOccurred(), "created a new overlay in a leftover directory")
	})

	ginkgo.It("uses the edited branch on the next activation", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		repo := gittest.NewRepo(t, root, "api")
		gittest.Run(t, repo, "branch", "first")
		gittest.Run(t, repo, "branch", "second")
		service := &OverlayService{d: d}
		save := func(branch string) error {
			_, err := service.Save("review", "", []config.OverlayRepo{{Repo: "api", Branch: branch}}, nil)
			return err
		}
		use := func(id string) jobs.Info {
			info, err := service.Use(id)
			return waitJob(t, d, info, err)
		}
		Expect(save("first")).To(Succeed())
		if job := use("review"); job.Status != jobs.Succeeded {
			ginkgo.Fail(fmt.Sprintf("first activation: %+v", job))
		}
		Expect(save("second")).To(HaveOccurred(), "the saved branch no longer matches the running checkout")
		if job := use(""); job.Status != jobs.Succeeded {
			ginkgo.Fail(fmt.Sprintf("deactivation: %+v", job))
		}
		Expect(save("second")).To(Succeed())
		worktree := overlay.WorktreePath(root, "review", "api")
		gittest.Write(t, worktree, "local", "do not move")
		if job := use("review"); job.Status != jobs.Failed {
			ginkgo.Fail(fmt.Sprintf("carried uncommitted work to another branch: %+v", job))
		}
		views, err := service.List()
		Expect(err).NotTo(HaveOccurred())
		Expect(views).To(HaveLen(1))
		Expect(views[0].Repos[0].Branch).To(Equal("second"))
		Expect(views[0].Worktrees[0].Branch).To(Equal("first"))
		Expect(os.Remove(filepath.Join(worktree, "local"))).To(Succeed())
		if job := use("review"); job.Status != jobs.Succeeded {
			ginkgo.Fail(fmt.Sprintf("reactivation: %+v", job))
		}
		Expect(gittest.Run(t, worktree, "branch", "--show-current")).To(Equal("second"))
	})
})
