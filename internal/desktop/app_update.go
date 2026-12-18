package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/literallyJoel/stack-orchestrator/internal/release"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
)

const appUpdateEvent = "app:update"

// AppUpdates says whether a release newer than this app has been published.
type AppUpdates struct {
	// Version is this app's.
	Version string `json:"version"`
	// Latest is the latest release's tag and URL its page, or empty before
	// the first check has read them.
	Latest string `json:"latest"`
	URL    string `json:"url"`
	// Available is whether Latest is newer than this app.
	Available bool `json:"available"`
	// Development is whether this is a development build, which is not
	// updated from releases.
	Development bool `json:"development"`
}

func appUpdates(info server.UpdateInfo) AppUpdates {
	return AppUpdates{Version: info.Version, Latest: info.Latest, URL: info.URL, Available: info.Available, Development: server.ReleaseVersion() == ""}
}

// AppUpdateService keeps the app up to date with its releases: it looks for a
// new one on start and every few hours, as the server does, and installs one
// in place of the app, then starts it again.
type AppUpdateService struct {
	checker    *server.UpdateChecker
	installing sync.Mutex
}

func newAppUpdates(toUI func(string, any)) *AppUpdateService {
	s := &AppUpdateService{}
	s.checker = server.NewUpdateChecker(release.GitHub, func(info server.UpdateInfo) {
		toUI(appUpdateEvent, appUpdates(info))
	})
	return s
}

func (s *AppUpdateService) State() AppUpdates { return appUpdates(s.checker.Info()) }

func (s *AppUpdateService) Check() (AppUpdates, error) {
	err := s.checker.Check(context.Background())
	return s.State(), err
}

// ReleaseNotes reads changes for either side of a connection, even before
// the server and app agree on their API.
func (s *AppUpdateService) ReleaseNotes(ctx context.Context, plugin, from, to string) ([]release.Note, error) {
	return release.GitHub.Notes(ctx, plugin, from, to)
}

// Install replaces this app with its release version, such as 1.4.0, which
// may be older than the latest when a server needs it, then starts it again
// and quits. The server on this computer restarts with it (dialLocal).
func (s *AppUpdateService) Install(version string) error {
	if server.ReleaseVersion() == "" {
		return errors.New("this is a development build, which is not updated from releases")
	}
	if !s.installing.TryLock() {
		return errors.New("the app is already being updated")
	}
	defer s.installing.Unlock()
	exe, err := ownExecutable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	tag := release.Tag(version)
	archive, err := release.GitHub.Download(ctx, tag, clientAsset, "")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(archive) }()
	restart, err := installClient(archive, exe, tag)
	if err != nil {
		return err
	}
	if err := startAfterExit(restart); err != nil {
		return fmt.Errorf("installed %s, but could not start it. Start Stack Orchestrator again: %w", tag, err)
	}
	application.Get().Quit()
	return nil
}

// checkClient checks that the app at exe runs here and is the release tagged
// tag, before it replaces this one.
func checkClient(exe, tag string) error {
	out, err := exec.Command(exe, "server", "version").Output() // #nosec G204 -- The app release being installed, checked against its release's checksum.
	if got := strings.TrimSpace(string(out)); err == nil && got != tag {
		err = fmt.Errorf("it is %q, not %s", got, tag)
	}
	if err != nil {
		return fmt.Errorf("the downloaded app does not run here, so it was not installed: %w", err)
	}
	return nil
}

func cannotReplace(path string, err error) error {
	return fmt.Errorf("Stack Orchestrator cannot update itself, because it cannot change %s (%w). Download the update from its release page instead", path, err)
}

// startAfterExit runs argv once this process has exited, so the new build
// never runs beside the old one.
func startAfterExit(argv []string) error {
	wait := `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; shift; exec "$@"`
	cmd := exec.Command("/bin/sh", append([]string{"-c", wait, "sh", strconv.Itoa(os.Getpid())}, argv...)...) // #nosec G204 -- argv starts the app just installed.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
