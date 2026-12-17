// Package catalogue reads the plugin catalogue: catalogue.json, an asset of
// the GitHub release named `plugins` that each plugin release rewrites
// (build/plugin-release.sh), and downloads the archives it lists.
package catalogue

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
)

// URL is where the catalogue is published.
const URL = "https://github.com/literallyJoel/stack-orchestrator/releases/download/plugins/catalogue.json"

var client = &http.Client{Timeout: 5 * time.Minute}

// Platform is this program's key in a version's Archives.
const Platform = runtime.GOOS + "-" + runtime.GOARCH

// Catalogue lists every released version of each plugin, oldest first.
type Catalogue struct {
	Plugins map[string][]Version `json:"plugins"`
}

// Version is one release of a plugin.
type Version struct {
	Version     string             `json:"version"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Contracts   manifest.Contracts `json:"contracts"`
	// Chunks is the SHA-256 of the UI's chunks.json, empty without a UI.
	Chunks string `json:"chunks"`
	// Desktop is whether the plugin has a desktop part, which the desktop
	// app installs from the same archive.
	Desktop bool `json:"desktop"`
	// Archives maps "<os>-<arch>" (GOOS-GOARCH) to a download. One archive
	// holds every part, and the server and the app each take the one built
	// for their own platform.
	Archives map[string]Archive `json:"archives"`
}

// Archive is a plugin zip and the SHA-256 (hex) it must have.
type Archive struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// Find returns the archive of a plugin version for a platform ("linux-amd64").
func (c Catalogue) Find(id, version, platform string) (Archive, error) {
	for _, v := range c.Plugins[id] {
		if v.Version != version {
			continue
		}
		a, ok := v.Archives[platform]
		if !ok {
			return Archive{}, fmt.Errorf("plugin %s %s has no build for %s", id, version, platform)
		}
		return a, nil
	}
	return Archive{}, fmt.Errorf("plugin %s has no version %s", id, version)
}

// Fetch reads the catalogue at url.
func Fetch(ctx context.Context, url string) (Catalogue, error) {
	var c Catalogue
	body, err := get(ctx, url)
	if err != nil {
		return c, err
	}
	defer func() { _ = body.Close() }()
	if err := json.NewDecoder(body).Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", url, err)
	}
	return c, nil
}

// Download saves the archive at url to a new temporary file and returns its
// path. The caller removes it. Nothing is checked here: the store verifies the
// SHA-256 when it installs.
func Download(ctx context.Context, url string) (string, error) {
	body, err := get(ctx, url)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()
	f, err := os.CreateTemp("", "plugin-*.zip")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, body); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

// Latest returns the newest release built for this platform that the host
// can run. A newly published patch to an older series may be listed last.
func (c Catalogue) Latest(id string, incompatible func(*manifest.Manifest) []string) (Version, bool) {
	var latest Version
	var best *semver.Version
	for _, v := range c.Plugins[id] {
		if _, ok := v.Archives[Platform]; !ok {
			continue
		}
		n, err := semver.StrictNewVersion(v.Version)
		if err != nil || best != nil && !n.GreaterThan(best) {
			continue
		}
		if len(incompatible(&manifest.Manifest{Contracts: v.Contracts})) == 0 {
			latest, best = v, n
		}
	}
	return latest, best != nil
}
