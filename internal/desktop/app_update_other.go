//go:build !darwin

package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/literallyJoel/stack-orchestrator/internal/release"
)

// clientAsset is the release's archive of the app for this computer, which
// holds it at clientInArchive (build/release-assets.sh).
var clientAsset = "stack-orchestrator-client-linux-" + runtime.GOARCH + ".tar.gz"

const clientInArchive = "stack-orchestrator/stack-orchestrator"

// installClient replaces the app's executable, exe, with the one in the
// archive of the release tagged tag, in one rename, and returns the command
// that starts it.
func installClient(archive, exe, tag string) ([]string, error) {
	staged, err := os.CreateTemp(filepath.Dir(exe), "."+filepath.Base(exe)+".update-*")
	if err != nil {
		return nil, cannotReplace(exe, err)
	}
	defer func() { _ = os.Remove(staged.Name()) }()
	err = release.Extract(archive, clientInArchive, staged)
	if err == nil {
		err = staged.Chmod(0o755)
	}
	if err := errors.Join(err, staged.Close()); err != nil {
		return nil, err
	}
	if err := checkClient(staged.Name(), tag); err != nil {
		return nil, err
	}
	if err := os.Rename(staged.Name(), exe); err != nil {
		return nil, cannotReplace(exe, err)
	}
	return append([]string{exe}, os.Args[1:]...), nil
}
