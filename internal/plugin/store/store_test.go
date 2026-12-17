package store

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// buildArchive writes a plugin zip with a manifest for id and version plus
// files (path to content), and returns its path and SHA-256.
func buildArchive(t testing.TB, id, version string, files map[string]string) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), id+"-"+version+".zip")
	out, err := os.Create(path)
	Expect(err).NotTo(HaveOccurred())
	zw := zip.NewWriter(out)
	all := map[string]string{
		"plugin.json": fmt.Sprintf(`{"id":%q,"name":"Test","version":%q,"contracts":{"protocol":"^0.1.0"}}`, id, version),
	}
	for name, content := range files {
		all[name] = content
	}
	for name, content := range all {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(0o644)
		if name == "bin/run" {
			hdr.SetMode(0o755)
		}
		w, err := zw.CreateHeader(hdr)
		Expect(err).NotTo(HaveOccurred())
		Expect(w.Write([]byte(content))).Error().NotTo(HaveOccurred())
	}
	Expect(zw.Close()).To(Succeed())
	Expect(out.Close()).To(Succeed())
	sum, err := fileSHA256(path)
	Expect(err).NotTo(HaveOccurred())
	return path, sum
}

func install(t testing.TB, s *Store, id, version string, files map[string]string) {
	t.Helper()
	path, sum := buildArchive(t, id, version, files)
	gotID, gotVersion, err := s.Install(path, sum, nil)
	Expect(err).NotTo(HaveOccurred())
	Expect(gotID).To(Equal(id))
	Expect(gotVersion).To(Equal(version))
}

func blobCount(t testing.TB, s *Store) int {
	t.Helper()
	entries, err := os.ReadDir(s.blobDir())
	if err != nil && !os.IsNotExist(err) {
		ginkgo.Fail(fmt.Sprint(err))
	}
	return len(entries)
}

func hashOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

var _ = ginkgo.Describe("Plugin storage", func() {
	ginkgo.It("installs and materialises plugin files", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		install(t, s, "demo", "1.0.0", map[string]string{"bin/run": "#!/bin/sh\n", "ui/app.js": "app"})

		dst := filepath.Join(t.TempDir(), "demo")
		Expect(s.Materialise("demo", "1.0.0", dst)).To(Succeed())
		if b, err := os.ReadFile(filepath.Join(dst, "ui", "app.js")); err != nil || string(b) != "app" {
			ginkgo.Fail(fmt.Sprintf("ui/app.js = %q, %v", b, err))
		}
		Expect(os.Stat(filepath.Join(dst, "plugin.json"))).Error().NotTo(HaveOccurred())
		info, err := os.Stat(filepath.Join(dst, "bin", "run"))
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm() & 0o100).NotTo(BeNumerically("==", 0))
		st, err := s.State()
		Expect(err).NotTo(HaveOccurred())
		if got := st["demo"]; got.Version != "1.0.0" || got.Enabled || got.Previous != "" {
			ginkgo.Fail(fmt.Sprintf("state = %+v, want 1.0.0 installed, disabled, no previous", got))
		}
	})

	ginkgo.It("hard-links plain files", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		s := Open(root)
		install(t, s, "demo", "1.0.0", map[string]string{"data.txt": "data"})
		materialise := func(name string) fs.FileInfo {
			t.Helper()
			dst := filepath.Join(root, name)
			Expect(s.Materialise("demo", "1.0.0", dst)).To(Succeed())
			file, err := os.Stat(filepath.Join(dst, "data.txt"))
			Expect(err).NotTo(HaveOccurred())
			return file
		}
		first := materialise("first")
		if err := os.Link(filepath.Join(root, "first", "data.txt"), filepath.Join(root, "probe")); err != nil {
			ginkgo.Skip(fmt.Sprintf("cannot create hard links on this filesystem: %v", err))
		}
		Expect(os.SameFile(first, materialise("second"))).To(BeTrue(), "the two installations keep separate copies of data.txt")
	})

	ginkgo.It("shares blobs across versions", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		install(t, s, "demo", "1.0.0", map[string]string{"shared.js": "same", "only1.js": "one"})
		before := blobCount(t, s) // plugin.json, shared.js, only1.js
		install(t, s, "demo", "1.1.0", map[string]string{"shared.js": "same", "only2.js": "two"})

		// 1.1.0 adds its own plugin.json and only2.js; shared.js is not stored again.
		Expect(blobCount(t, s)).To(Equal(before + 2))
		st, err := s.State()
		Expect(err).NotTo(HaveOccurred())
		if got := st["demo"]; got.Version != "1.1.0" || got.Previous != "1.0.0" {
			ginkgo.Fail(fmt.Sprintf("state = %+v, want 1.1.0 with previous 1.0.0", got))
		}
	})

	ginkgo.It("rolls back to the previous version", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		Expect(s.Rollback("demo")).To(HaveOccurred(), "Rollback of an uninstalled plugin succeeded")
		install(t, s, "demo", "1.0.0", nil)
		Expect(s.Rollback("demo")).To(HaveOccurred(), "Rollback with no previous version succeeded")
		install(t, s, "demo", "1.1.0", nil)
		Expect(s.SetEnabled("demo", true)).To(Succeed())

		Expect(s.Rollback("demo")).To(Succeed())
		st, _ := s.State()
		if got := st["demo"]; got.Version != "1.0.0" || got.Previous != "1.1.0" || !got.Enabled {
			ginkgo.Fail(fmt.Sprintf("after rollback state = %+v, want 1.0.0 with previous 1.1.0, still enabled", got))
		}
		// The version rolled back to is still runnable.
		Expect(s.Materialise("demo", "1.0.0", filepath.Join(t.TempDir(), "demo"))).To(Succeed())
	})

	ginkgo.It("retains only the current and previous versions", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		install(t, s, "demo", "1.0.0", nil)
		install(t, s, "demo", "1.1.0", nil)
		install(t, s, "demo", "1.2.0", nil)

		Expect(s.Materialise("demo", "1.0.0", t.TempDir())).To(HaveOccurred(), "1.0.0 is still installed after two newer versions")
		for _, v := range []string{"1.1.0", "1.2.0"} {
			Expect(s.Materialise("demo", v, filepath.Join(t.TempDir(), v))).To(Succeed())
		}
	})

	// Installing the previous version again must not delete the version it just
	// stored.
	ginkgo.It("reinstalls a previous version", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		install(t, s, "demo", "1.0.0", nil)
		install(t, s, "demo", "1.1.0", nil)
		install(t, s, "demo", "1.0.0", nil)

		Expect(s.Materialise("demo", "1.0.0", filepath.Join(t.TempDir(), "demo"))).To(Succeed())
		st, _ := s.State()
		if got := st["demo"]; got.Version != "1.0.0" || got.Previous != "1.1.0" {
			ginkgo.Fail(fmt.Sprintf("state = %+v, want 1.0.0 with previous 1.1.0", got))
		}
	})

	ginkgo.It("reclaims blobs of dropped versions", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		install(t, s, "demo", "1.0.0", map[string]string{"old.js": "old", "kept.js": "kept"})
		install(t, s, "demo", "1.1.0", map[string]string{"kept.js": "kept"})
		install(t, s, "demo", "1.2.0", map[string]string{"kept.js": "kept"}) // drops 1.0.0

		Expect(s.GC()).To(Succeed())
		if _, err := os.Stat(s.blobPath(hashOf("old"))); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("blob of the dropped version survived GC: %v", err))
		}
		if _, err := os.Stat(s.blobPath(hashOf("kept"))); err != nil {
			ginkgo.Fail(fmt.Sprintf("blob of a kept version was removed: %v", err))
		}
		Expect(s.Materialise("demo", "1.1.0", filepath.Join(t.TempDir(), "demo"))).To(Succeed())
	})

	ginkgo.It("leaves no files after a checksum failure", func() {
		t := ginkgo.GinkgoTB()
		appDir := t.TempDir()
		s := Open(appDir)
		path, _ := buildArchive(t, "demo", "1.0.0", map[string]string{"a.js": "a"})

		if _, _, err := s.Install(path, hashOf("something else"), nil); err == nil {
			ginkgo.Fail("Install accepted an archive with the wrong checksum")
		}
		if _, err := os.Stat(filepath.Join(appDir, "plugins")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("plugins folder exists after a rejected install: %v", err))
		}
	})

	ginkgo.It("rejects paths outside the plugin folder", func() {
		t := ginkgo.GinkgoTB()
		appDir := t.TempDir()
		s := Open(appDir)
		path, sum := buildArchive(t, "demo", "1.0.0", map[string]string{"a.js": "a", "../escape.js": "x"})

		if _, _, err := s.Install(path, sum, nil); err == nil {
			ginkgo.Fail("Install accepted a file outside the plugin folder")
		}
		Expect(blobCount(t, s)).To(BeNumerically("==", 0), "a rejected archive left blobs behind")
	})

	ginkgo.It("requires installation before enabling a plugin", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		Expect(s.SetEnabled("demo", true)).To(HaveOccurred(), "SetEnabled on an uninstalled plugin succeeded")
		install(t, s, "demo", "1.0.0", nil)
		Expect(s.SetEnabled("demo", true)).To(Succeed())
		// State is read from disk, so a new Store sees it.
		st, err := Open(filepath.Dir(s.dir)).State()
		Expect(err).NotTo(HaveOccurred())
		Expect(st["demo"].Enabled).To(BeTrue(), "enabled flag was not saved")
		info, err := os.Stat(s.statePath())
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm()).To(BeNumerically("==", 0o600))
	})

	ginkgo.It("tracks active files and manifest through install and rollback", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		Expect(s.CurrentManifest("demo")).Error().To(HaveOccurred(), "found a manifest before install")
		checkCurrent := func(want string) {
			t.Helper()
			m, err := s.CurrentManifest("demo")
			Expect(err).NotTo(HaveOccurred())
			Expect(m.Version).To(Equal(want))
			got, err := s.ReadCurrentFile("demo", "ui/app.js")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(got)).To(Equal(want))
		}
		for _, version := range []string{"1.0.0", "1.1.0"} {
			install(t, s, "demo", version, map[string]string{"ui/app.js": version})
			checkCurrent(version)
		}
		if m, err := s.Manifest("demo", "1.0.0"); err != nil || m.Version != "1.0.0" {
			ginkgo.Fail(fmt.Sprintf("previous manifest = %+v, %v", m, err))
		}
		Expect(s.ReadCurrentFile("demo", "missing")).Error().To(MatchError(fs.ErrNotExist))
		Expect(s.Rollback("demo")).To(Succeed())
		checkCurrent("1.0.0")
	})

	ginkgo.It("keeps installed blobs when state is missing", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		s := Open(root)
		install(t, s, "demo", "1.0.0", nil)
		saved := filepath.Join(root, "saved")
		Expect(os.Rename(s.statePath(), saved)).To(Succeed())
		Expect(s.GC()).To(Succeed())
		Expect(os.Rename(saved, s.statePath())).To(Succeed())
		if _, err := s.CurrentManifest("demo"); err != nil {
			ginkgo.Fail(fmt.Sprintf("manifest after restoring inventory: %v", err))
		}
	})

	ginkgo.It("aborts collection before deletion when a file list is missing", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		s := Open(root)
		install(t, s, "demo", "1.0.0", map[string]string{"ui/app.js": "old"})
		install(t, s, "demo", "1.1.0", nil)
		list := s.versionPath("demo", "1.0.0")
		saved := filepath.Join(root, "saved")
		Expect(os.Rename(list, saved)).To(Succeed())
		Expect(s.GC()).To(HaveOccurred(), "collected files with an incomplete inventory")
		Expect(os.Rename(saved, list)).To(Succeed())
		Expect(s.Rollback("demo")).To(Succeed())
		if data, err := s.ReadCurrentFile("demo", "ui/app.js"); err != nil || string(data) != "old" {
			ginkgo.Fail(fmt.Sprintf("asset after restoring file list = %q, %v", data, err))
		}
	})

	ginkgo.It("removes both versions while preserving shared blobs", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		install(t, s, "demo", "1.0.0", map[string]string{"old.js": "old", "shared.js": "shared"})
		install(t, s, "demo", "1.1.0", map[string]string{"new.js": "new", "shared.js": "shared"})
		install(t, s, "other", "1.0.0", map[string]string{"shared.js": "shared"})

		Expect(s.Remove("demo")).To(Succeed())
		st, err := s.State()
		Expect(err).NotTo(HaveOccurred())
		Expect(st).To(HaveLen(1))
		Expect(st["other"].Version).To(Equal("1.0.0"))
		for _, gone := range []string{"old", "new"} {
			if _, err := os.Stat(s.blobPath(hashOf(gone))); !os.IsNotExist(err) {
				ginkgo.Fail(fmt.Sprintf("blob %q survived Remove: %v", gone, err))
			}
		}
		Expect(s.Materialise("other", "1.0.0", filepath.Join(t.TempDir(), "other"))).To(Succeed())
		Expect(s.Remove("demo")).To(HaveOccurred(), "removed a plugin that is not installed")
	})

	ginkgo.It("treats the app directory as a literal path", func() {
		t := ginkgo.GinkgoTB()
		s := Open(filepath.Join(t.TempDir(), "[workspace]"))
		install(t, s, "demo", "1.0.0", map[string]string{"a.js": "keep"})
		Expect(s.GC()).To(Succeed())
		if got, err := s.ReadCurrentFile("demo", "a.js"); err != nil || string(got) != "keep" {
			ginkgo.Fail(fmt.Sprintf("installed file after GC = %q, %v", got, err))
		}
	})

	ginkgo.It("prevents required dependency cycles on install and rollback", func() {
		t := ginkgo.GinkgoTB()
		s := Open(t.TempDir())
		requires := func(id, dep string) map[string]string {
			return map[string]string{"plugin.json": fmt.Sprintf(`{"id":%q,"name":"Test","version":"1.0.0","contracts":{"protocol":"^0.1.0"},"dependencies":{"required":[%q]}}`, id, dep)}
		}
		install(t, s, "first", "1.0.0", requires("first", "second"))
		path, sum := buildArchive(t, "second", "1.0.0", requires("second", "first"))
		if _, _, err := s.Install(path, sum, nil); err == nil {
			ginkgo.Fail("installed a cycle")
		}
		install(t, s, "first", "1.1.0", nil)
		install(t, s, "second", "1.0.0", requires("second", "first"))
		Expect(s.Rollback("first")).To(HaveOccurred(), "rolled back into a cycle")
		if st, err := s.State(); err != nil || st["first"].Version != "1.1.0" || st["second"].Version != "1.0.0" {
			ginkgo.Fail(fmt.Sprintf("state after refused rollback = %+v, %v", st, err))
		}
	})
})
