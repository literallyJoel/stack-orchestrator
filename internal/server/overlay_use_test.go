package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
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
})
