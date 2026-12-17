package plugintest

import (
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

// Build compiles a fixture once per test process. Some integration tests
// isolate PATH after building, so the cache must work without access to Go.
func Build(t testing.TB, dir string) []byte {
	t.Helper()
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
