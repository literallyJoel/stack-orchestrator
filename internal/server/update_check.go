package server

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/release"
)

// UpdateEvent is sent when the answer of ServerService.Updates changes.
const UpdateEvent = "server:update"

const updateCheckEvery = 6 * time.Hour

// UpdateInfo says whether a release newer than the running server has been
// published.
type UpdateInfo struct {
	// Version is the running server's.
	Version string `json:"version"`
	// Latest is the latest release's tag and URL its page, or empty before
	// the first check has read them.
	Latest string `json:"latest"`
	URL    string `json:"url"`
	// Available is whether Latest is newer than Version. It is never true for
	// a development build, which is not updated from releases.
	Available bool `json:"available"`
}

// UpdateChecker looks for a release newer than this build on start and every
// few hours. It only reports: the server is updated by its command line or
// ServerService.Update, and the app by its own updater.
type UpdateChecker struct {
	client  release.Client
	changed func(UpdateInfo)

	mu   sync.Mutex
	info UpdateInfo
	stop context.CancelFunc
	done chan struct{}
}

func NewUpdateChecker(client release.Client, changed func(UpdateInfo)) *UpdateChecker {
	return &UpdateChecker{client: client, changed: changed, info: UpdateInfo{Version: Version()}}
}

func (c *UpdateChecker) Info() UpdateInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// Start begins checking in the background, unless this is a development build.
func (c *UpdateChecker) Start() {
	if ReleaseVersion() == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.stop, c.done = cancel, make(chan struct{})
	go func() {
		defer close(c.done)
		tick := time.NewTicker(updateCheckEvery)
		defer tick.Stop()
		for {
			if err := c.Check(ctx); err != nil {
				log.Printf("Could not check for an update: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}

func (c *UpdateChecker) Stop() {
	if c.stop != nil {
		c.stop()
		<-c.done
	}
}

// Failed checks leave the last successful result available, including offline.
func (c *UpdateChecker) Check(ctx context.Context) error {
	if ReleaseVersion() == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	latest, err := c.client.Latest(ctx)
	var newer bool
	if err == nil {
		newer, err = release.Newer(latest.Version, ReleaseVersion())
	}
	if err != nil {
		return err
	}
	info := UpdateInfo{Version: Version(), Latest: latest.Tag, URL: latest.URL, Available: newer}
	c.mu.Lock()
	changed := info != c.info
	c.info = info
	c.mu.Unlock()
	if changed {
		c.changed(info)
	}
	return nil
}
