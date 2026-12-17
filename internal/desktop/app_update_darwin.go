package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// clientAsset is the release's archive of the app, a universal build, which
// holds the bundle clientInArchive (release.yml).
const (
	clientAsset     = "stack-orchestrator-client-darwin-universal.zip"
	clientInArchive = "Stack Orchestrator.app"
)

// installClient replaces the app's bundle, the .app that holds its executable
// exe, with the one in the archive of the release tagged tag, in one step,
// and returns the command that starts it.
func installClient(archive, exe, tag string) ([]string, error) {
	bundle := exe
	for !strings.HasSuffix(bundle, ".app") {
		if filepath.Dir(bundle) == bundle {
			return nil, errors.New("the app is not in a .app bundle, so it cannot update itself")
		}
		bundle = filepath.Dir(bundle)
	}
	dir, err := os.MkdirTemp(filepath.Dir(bundle), ".stack-orchestrator-update-*")
	if err != nil {
		return nil, cannotReplace(bundle, err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	// ditto unpacks the archive as release.yml packed it, keeping the
	// bundle's signature and permissions.
	if out, err := exec.Command("ditto", "-x", "-k", archive, dir).CombinedOutput(); err != nil { // #nosec G204 -- Unpacks the downloaded release into a new folder.
		return nil, fmt.Errorf("could not unpack the update: %s", strings.TrimSpace(string(out)+" "+err.Error()))
	}
	staged := filepath.Join(dir, clientInArchive)
	inBundle, err := filepath.Rel(bundle, exe)
	if err != nil {
		return nil, err
	}
	if err := checkClient(filepath.Join(staged, inBundle), tag); err != nil {
		return nil, err
	}
	// Swapping the bundles replaces the app at once, and leaves the old one
	// in dir to be removed.
	if err := unix.RenamexNp(staged, bundle, unix.RENAME_SWAP); err != nil {
		return nil, cannotReplace(bundle, err)
	}
	return append([]string{"open", "-n", bundle, "--args"}, os.Args[1:]...), nil
}
