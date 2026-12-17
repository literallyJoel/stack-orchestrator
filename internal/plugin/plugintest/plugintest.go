// Package plugintest installs plugins into a store, and isolates the
// keychain, for tests.
package plugintest

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
)

// Install installs the plugin whose manifest is manifestJSON, with no other
// files, and returns its ID.
func Install(t testing.TB, st *store.Store, manifestJSON string) string {
	t.Helper()
	return InstallFiles(t, st, map[string][]byte{"plugin.json": []byte(manifestJSON)})
}

// InstallFiles installs an archive of files, by path, which include
// plugin.json, and returns the plugin's ID.
func InstallFiles(t testing.TB, st *store.Store, files map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plugin.zip")
	f, err := os.Create(path) // #nosec G304 -- A file in the test's own folder.
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range files {
		hdr := &zip.FileHeader{Name: name, Method: zip.Store}
		hdr.SetMode(0o755)
		w, err := zw.CreateHeader(hdr)
		if err == nil {
			_, err = w.Write(data)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	id, _, err := st.InstallFile(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// InstallBuilt builds the plugin whose plugin.json is in dir, as
// build/plugin-release.sh does: its server part from dir's Go main package and
// its desktop part from dir/desktop, each at the path its command names. It
// installs the plugin into st and enables it, so a server or app started over
// the store runs it.
func InstallBuilt(t testing.TB, st *store.Store, id, dir string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "plugin.json")) // #nosec G304 -- The plugin's folder in this repository.
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"plugin.json": data}
	for pkg, part := range map[string]*manifest.Part{dir: m.Server, filepath.Join(dir, "desktop"): m.Desktop} {
		if part != nil {
			files[part.Command[0]] = Build(t, pkg)
		}
	}
	InstallFiles(t, st, files)
	if err := st.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}
}

// PrivateKeychain keeps the test's secrets in a folder of its own: with no
// secret-tool on PATH, the keychain package falls back to a private file. On
// macOS the keychain is the user's login Keychain, so the test is skipped, as
// the keychain package's own tests are.
func PrivateKeychain(t testing.TB) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		t.Skip("would write to the login Keychain")
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}
