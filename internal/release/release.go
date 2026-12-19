// Package release reads the GitHub releases that hold the app, the server and
// the plugin catalogue. Every request to GitHub goes through Get.
package release

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
)

// Repo is the GitHub repository whose releases hold the app and server.
const Repo = "literallyJoel/stack-orchestrator"

// Client names where GitHub's API and downloads are; tests point it at a local
// server.
type Client struct{ API, Web string }

// GitHub is GitHub itself.
var GitHub = Client{API: "https://api.github.com", Web: "https://github.com"}

// Release is a published release of the app.
type Release struct {
	// Tag is the release's tag, such as v1.4.0.
	Tag string
	// Version is the tag without its v, such as 1.4.0.
	Version string
	// URL is the release's page.
	URL string
}

// Tag accepts a release number or an app tag.
func Tag(version string) string { return tagPrefix("") + strings.TrimPrefix(version, "v") }

func tagPrefix(plugin string) string {
	if plugin == "" {
		return "v"
	}
	return "plugin-" + plugin + "/v"
}

func PluginTag(plugin, version string) string {
	return tagPrefix(plugin) + strings.TrimPrefix(version, "v")
}

func stableTag(tag, prefix string) *semver.Version {
	number, ok := strings.CutPrefix(tag, prefix)
	if !ok {
		return nil
	}
	v, err := semver.StrictNewVersion(number)
	if err != nil || v.Prerelease() != "" || v.Metadata() != "" {
		return nil
	}
	return v
}

// AppVersion recognises published app tags only. Development servers can
// report a commit, a module version or a Go pseudo-version instead.
func AppVersion(tag string) string {
	if version := stableTag(tag, tagPrefix("")); version != nil {
		return version.String()
	}
	return ""
}

// Newer reports whether version a is newer than version b. Either may start
// with a v.
func Newer(a, b string) (bool, error) {
	x, err := semver.NewVersion(a)
	if err != nil {
		return false, err
	}
	y, err := semver.NewVersion(b)
	if err != nil {
		return false, err
	}
	return x.GreaterThan(y), nil
}

var httpClient = &http.Client{Timeout: 5 * time.Minute}

// Get opens url, one of GitHub's API or release download addresses. The caller
// closes the body.
func Get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

// readSmall reads the small text file at url.
func readSmall(ctx context.Context, url string) ([]byte, error) {
	body, err := Get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	return io.ReadAll(io.LimitReader(body, 1<<20))
}

// Latest returns the latest release of the app. Plugin releases are never
// marked as the latest ("make-latest" in release-please-config.json).
func (c Client) Latest(ctx context.Context) (Release, error) {
	url := c.API + "/repos/" + Repo + "/releases/latest"
	data, err := readSmall(ctx, url)
	if err != nil {
		return Release{}, err
	}
	var r struct {
		Tag string `json:"tag_name"`
		URL string `json:"html_url"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return Release{}, fmt.Errorf("%s: %w", url, err)
	}
	version := AppVersion(r.Tag)
	if version == "" {
		return Release{}, fmt.Errorf("%s: the latest release's tag %q is not a stable app release", url, r.Tag)
	}
	return Release{Tag: r.Tag, Version: version, URL: r.URL}, nil
}

// PageURL is the page of the release tagged tag.
func (c Client) PageURL(tag string) string { return c.Web + "/" + Repo + "/releases/tag/" + tag }

// DownloadURL is the address the assets of the release tagged tag are under.
func (c Client) DownloadURL(tag string) string {
	return c.Web + "/" + Repo + "/releases/download/" + tag
}

// AssetURL is where an asset of the release tagged tag is downloaded from.
func (c Client) AssetURL(tag, asset string) string { return c.DownloadURL(tag) + "/" + asset }

// DesktopAPI returns the desktop API version the release offers plugins, from
// the desktop-api.txt release.yml adds: a line holding the release's version
// and that API, such as "0.4.0 0.1.5".
func (c Client) DesktopAPI(ctx context.Context, tag string) (string, error) {
	url := c.AssetURL(tag, "desktop-api.txt")
	data, err := readSmall(ctx, url)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 || fields[0] != AppVersion(tag) || stableTag(fields[1], "") == nil {
		return "", fmt.Errorf("%s: expected the release version for %s and a desktop API version", url, tag)
	}
	return fields[1], nil
}

// Download saves an asset of the release tagged tag to a new file in dir (the
// temporary folder when it is empty) and returns its path, once it matches the
// release's SHA256SUMS. The caller removes the file.
func (c Client) Download(ctx context.Context, tag, asset, dir string) (string, error) {
	sums, err := readSmall(ctx, c.AssetURL(tag, "SHA256SUMS"))
	if err != nil {
		return "", err
	}
	want, ok := checksum(string(sums), asset)
	if !ok {
		return "", fmt.Errorf("the %s release has no checksum for %s", tag, asset)
	}
	body, err := Get(ctx, c.AssetURL(tag, asset))
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()
	f, err := os.CreateTemp(dir, "stack-orchestrator-download-*")
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, hash), body)
	err = errors.Join(err, f.Close())
	if err == nil && hex.EncodeToString(hash.Sum(nil)) != want {
		err = fmt.Errorf("the downloaded %s does not match the %s release's checksum", asset, tag)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// checksum finds asset's SHA-256 in the text of a SHA256SUMS file, whose lines
// are a hash and a file name, as sha256sum prints them.
func checksum(sums, asset string) (string, bool) {
	for line := range strings.Lines(sums) {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./") == asset {
			return fields[0], true
		}
	}
	return "", false
}

// maxExtract bounds a program read from an archive, which has been checked
// against the release's checksum but should not fill the disk if it is wrong.
const maxExtract = 512 << 20

// Extract copies the file name, a path in the downloaded .tar.gz archive, to
// dst.
func Extract(archive, name string, dst io.Writer) error {
	f, err := os.Open(filepath.Clean(archive))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("it does not hold " + name)
		}
		if err != nil {
			return err
		}
		if h.Name != name || h.Typeflag != tar.TypeReg {
			continue
		}
		n, err := io.Copy(dst, io.LimitReader(tr, maxExtract+1))
		if err == nil && n > maxExtract {
			err = errors.New(name + " in it is too large")
		}
		return err
	}
}
