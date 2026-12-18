package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/chunk"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

// Call calls a plugin method, <id>.<Method>, for the UI SDK's call: on this
// computer when it is a method of the plugin's desktop part here, and on the
// server otherwise, which routes it to the plugin.
func (p *PluginService) Call(method string, args []any) (any, error) {
	// The app's services hold its Conn, which knows this computer's plugins.
	if conn, ok := p.c.(*Conn); ok && conn.plugins != nil {
		if out, desktop, err := conn.plugins.call(method, args); desktop {
			return out, err
		}
	}
	var out any
	err := callServer(p.c, method, &out, args...)
	return out, err
}

// The chunk cache keeps a chunk unused for this long, and trims the least
// recently used ones while it holds more than this many bytes.
const (
	chunkMaxAge    = 30 * 24 * time.Hour
	chunkCacheSize = 200 << 20
)

// pluginChunks serves plugins' UI bundles at /plugins/<id>/<version>/<name>:
// the connected server's, and those of the plugins installed on this computer,
// which need no server. Each chunk is fetched once and kept on this computer
// by its SHA-256, so plugin versions, plugins and servers share every chunk
// that did not change.
type pluginChunks struct {
	dir    string // <appDir>/plugin-cache/sha256
	server bundles
	client *clientPlugins
}

// bundles is where a plugin's UI bundle comes from: a PluginService on the
// server or on this computer.
type bundles interface {
	Bundle(id string) (map[string]string, error)
	Chunk(id, hash string) ([]byte, error)
}

func newPluginChunks(appDir string, c endpoint, client *clientPlugins) *pluginChunks {
	return &pluginChunks{dir: filepath.Join(appDir, "plugin-cache", "sha256"), server: &PluginService{c: c}, client: client}
}

// source is where the plugin's bundle at version comes from: this computer's
// store when it holds that version, and the connected server otherwise.
func (p *pluginChunks) source(id, version string) bundles {
	if installed, err := p.client.store.State(); err == nil && installed[id].Version == version {
		return p.client.service
	}
	return p.server
}

// middleware serves chunk requests and passes everything else to the app's
// own assets.
func (p *pluginChunks) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, "/plugins/")
		parts := strings.Split(rest, "/")
		if !ok || len(parts) != 3 {
			next.ServeHTTP(w, r)
			return
		}
		// The version picks the bundle's source. It is in the URL so that the
		// WebView loads a new version's modules instead of reusing the old ones.
		id, version, name := parts[0], parts[1], parts[2]
		data, err := p.chunk(p.source(id, version), id, name)
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			log.Printf("Load %q of plugin %q: %v", name, id, err) // #nosec G706 -- Quoted names from the WebView's own request.
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		// Cached files have no extension, and module scripts need a JavaScript type.
		w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
		// A plugin reinstalled with the same version keeps its URLs.
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data) // #nosec G705 -- A plugin chunk checked against its SHA-256, served as its type.
	})
}

// chunk returns the chunk the source's current version of the plugin lists
// under name, from the cache when it has it.
func (p *pluginChunks) chunk(src bundles, id, name string) ([]byte, error) {
	chunks, err := src.Bundle(id)
	if err != nil {
		return nil, err
	}
	hash, err := chunk.Resolve(chunks, name)
	if err != nil {
		return nil, err
	}
	file := filepath.Join(p.dir, hash)
	if data, err := os.ReadFile(file); err == nil { // #nosec G304 -- A path built from a checked SHA-256.
		// The modification time records the last use, for clean; failing to
		// record it only makes the chunk older to clean.
		now := time.Now()
		_ = os.Chtimes(file, now, now)
		return data, nil
	}
	data, err := src.Chunk(id, hash)
	if err != nil {
		return nil, err
	}
	if err := chunk.Verify(hash, data); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return data, store.WriteFile(file, data, 0o600)
}

// clean removes chunks unused for chunkMaxAge, then the least recently used
// ones until the cache holds at most chunkCacheSize bytes.
func (p *pluginChunks) clean(now time.Time) error {
	entries, err := os.ReadDir(p.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var kept []fs.FileInfo
	var size int64
	var errs []error
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if now.Sub(info.ModTime()) > chunkMaxAge {
			errs = append(errs, os.Remove(filepath.Join(p.dir, info.Name())))
			continue
		}
		kept = append(kept, info)
		size += info.Size()
	}
	slices.SortFunc(kept, func(a, b fs.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, info := range kept {
		if size <= chunkCacheSize {
			break
		}
		errs = append(errs, os.Remove(filepath.Join(p.dir, info.Name())))
		size -= info.Size()
	}
	return errors.Join(errs...)
}
