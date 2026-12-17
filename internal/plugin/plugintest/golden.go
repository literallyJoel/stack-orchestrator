package plugintest

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Golden compares the description of a contract with its golden file, whose
// first line is the version from the Version line of the contract's spec. With
// update it rewrites the file instead, but only once the spec's version has
// changed, so a changed contract needs a new version before it can be
// committed.
func Golden(t testing.TB, goldenFile, specFile, description string, update bool) {
	t.Helper()
	spec, err := os.ReadFile(specFile) // #nosec G304 -- A spec in this repository, named by the test.
	if err != nil {
		t.Fatal(err)
	}
	version := regexp.MustCompile(`(?m)^Version: (\S+)$`).FindSubmatch(spec)
	if version == nil {
		t.Fatalf("%s has no Version line", specFile)
	}
	header := "version " + string(version[1]) + "\n"
	want := header + description

	old, err := os.ReadFile(goldenFile) // #nosec G304 -- A golden file in this repository, named by the test.
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if update {
		if strings.HasPrefix(string(old), header) && string(old) != want {
			t.Fatalf("the contract changed but %s is still at version %s: raise its version first, then update", specFile, version[1])
		}
		if err := os.WriteFile(goldenFile, []byte(want), 0o600); err != nil { // #nosec G703 -- A golden file in this repository, named by the test.
			t.Fatal(err)
		}
		return
	}
	if string(old) != want {
		t.Errorf("the contract differs from %s. If the change is deliberate, raise the Version in %s, then run the test with -update and commit the golden file", goldenFile, specFile)
	}
}
