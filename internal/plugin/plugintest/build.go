package plugintest

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

var (
	buildMu  sync.Mutex
	programs = map[string][]byte{}
)

// Build compiles the server command from a plugin root.
func Build(t testing.TB, dir string) []byte {
	t.Helper()
	return buildPart(t, dir, "server")
}

// Some integration tests isolate PATH after building, so the cache must
// work without access to Go.
func buildPart(t testing.TB, root, part string) []byte {
	t.Helper()
	dir := filepath.Join(root, part)
	key, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	buildMu.Lock()
	defer buildMu.Unlock()
	if programs[key] == nil {
		programs[key] = compile(t, dir)
	}
	return programs[key]
}

// BuildRelease simulates release-please changing plugin.json without editing
// the checkout. A build with an overlay must never reuse the ordinary binary.
func BuildRelease(t testing.TB, dir, version string) (manifest, program []byte) {
	t.Helper()
	src := filepath.Join(dir, "plugin.json")
	data, err := os.ReadFile(src) // #nosec G304 -- The bundled plugin selected by the test.
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	fields["version"] = marshal(t, version)
	manifest = marshal(t, fields)
	work := t.TempDir()
	released := filepath.Join(work, "plugin.json")
	if err := os.WriteFile(released, manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(work, "overlay.json")
	mapping := map[string]map[string]string{"Replace": {src: released}}
	if err := os.WriteFile(overlay, marshal(t, mapping), 0o600); err != nil {
		t.Fatal(err)
	}
	return manifest, compile(t, filepath.Join(dir, "server"), "-overlay="+overlay)
}

func marshal(t testing.TB, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func compile(t testing.TB, dir string, flags ...string) []byte {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "program")
	args := append([]string{"build", "-o", bin}, flags...)
	if out, err := exec.Command("go", append(args, "./"+dir)...).CombinedOutput(); err != nil { // #nosec G204 -- Only the test fixture and its optional local Go overlay.
		t.Fatalf("build %s: %v\n%s", dir, err, out)
	}
	program, err := os.ReadFile(bin) // #nosec G304 -- The program just built in t.TempDir().
	if err != nil {
		t.Fatal(err)
	}
	return program
}
