package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakePlugins stands in for the server's PluginService with one plugin,
// hello, whose bundle has the given chunks.
type fakePlugins struct {
	chunks  map[string][]byte // by name
	fetched []string          // the hashes Chunk was asked for
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (f *fakePlugins) Bundle(id string) (map[string]string, error) {
	bundle := map[string]string{}
	for name, data := range f.chunks {
		bundle[name] = sha256Hex(data)
	}
	return bundle, nil
}

func (f *fakePlugins) Chunk(id, hash string) ([]byte, error) {
	f.fetched = append(f.fetched, hash)
	for _, data := range f.chunks {
		if sha256Hex(data) == hash {
			return data, nil
		}
	}
	return nil, errors.New("no such chunk")
}

// connectTo returns a session with a server that serves plugins.
func connectTo(t testing.TB, plugins any) serverSession {
	return connectToService(t, "PluginService", plugins)
}

// connectToService returns a session with a server that serves svc's methods
// as "<name>.<Method>".
func connectToService(t testing.TB, name string, svc any) serverSession {
	t.Helper()
	srv := rpc.NewServer(func() rpc.Hello { return rpc.Hello{Protocol: rpc.Protocol} })
	srv.Register(name, svc)
	serverSide, clientSide := net.Pipe()
	go srv.ServeConn(serverSide)
	client, err := rpc.NewClient(t.Context(), clientSide, nil)
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(client.Close)
	return serverSession{Client: client}
}

func get(t testing.TB, chunks *pluginChunks, path string) *httptest.ResponseRecorder {
	t.Helper()
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("app")) })
	rec := httptest.NewRecorder()
	chunks.middleware(app).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// changedChunk serves different content than the SHA-256 its bundle lists.
type changedChunk struct{ fakePlugins }

func (c *changedChunk) Chunk(id, hash string) ([]byte, error) { return []byte("changed"), nil }

var _ = ginkgo.Describe("Plugin UI cache", func() {
	ginkgo.It("serves cached chunks after reconnecting", func() {
		t := ginkgo.GinkgoTB()
		appDir := t.TempDir()
		badge := []byte(`export default function Badge() {}`)
		server := &fakePlugins{chunks: map[string][]byte{"badge.js": badge}}

		rec := get(t, newPluginChunks(appDir, connectTo(t, server), testClientPlugins(appDir)), "/plugins/hello/0.1.0/badge.js")
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Body.String()).To(Equal(string(badge)))
		Expect(rec.Header().Get("Content-Type")).To(ContainSubstring("javascript"))

		rec = get(t, newPluginChunks(appDir, connectTo(t, server), testClientPlugins(appDir)), "/plugins/hello/0.1.0/badge.js")
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Body.String()).To(Equal(string(badge)))
		Expect(server.fetched).To(HaveLen(1))

		chunks := newPluginChunks(appDir, connectTo(t, server), testClientPlugins(appDir))
		Expect(get(t, chunks, "/plugins/hello/0.1.0/menu.js").Code).To(Equal(http.StatusNotFound))
		Expect(get(t, chunks, "/sdk/react.js").Body.String()).To(Equal("app"))
	})

	ginkgo.It("rejects a chunk with the wrong hash", func() {
		t := ginkgo.GinkgoTB()
		appDir := t.TempDir()
		server := &changedChunk{fakePlugins{chunks: map[string][]byte{"badge.js": []byte("original")}}}
		chunks := newPluginChunks(appDir, connectTo(t, server), testClientPlugins(appDir))

		Expect(get(t, chunks, "/plugins/hello/0.1.0/badge.js").Code).To(Equal(http.StatusBadGateway))
		if entries, _ := os.ReadDir(chunks.dir); len(entries) != 0 {
			ginkgo.Fail(fmt.Sprintf("cached %d chunks", len(entries)))
		}
	})

	ginkgo.It("evicts old chunks before the least recently used ones", func() {
		t := ginkgo.GinkgoTB()
		chunks := newPluginChunks(t.TempDir(), nil, nil)
		now := time.Now()
		files := []struct {
			name string
			size int64
			age  time.Duration
		}{
			{"unused", 10, chunkMaxAge + time.Hour},
			{"older", chunkCacheSize / 2, 2 * time.Hour},
			{"newer", chunkCacheSize/2 + 1, time.Hour},
			{"newest", 10, 0},
		}
		Expect(os.MkdirAll(chunks.dir, 0o700)).To(Succeed())
		for _, f := range files {
			path := filepath.Join(chunks.dir, f.name)
			Expect(os.WriteFile(path, nil, 0o600)).To(Succeed())
			// A sparse file has the size without taking the space.
			Expect(os.Truncate(path, f.size)).To(Succeed())
			Expect(os.Chtimes(path, now.Add(-f.age), now.Add(-f.age))).To(Succeed())
		}

		Expect(chunks.clean(now)).To(Succeed())
		entries, err := os.ReadDir(chunks.dir)
		Expect(err).NotTo(HaveOccurred())
		var left []string
		for _, e := range entries {
			left = append(left, e.Name())
		}
		if want := []string{"newer", "newest"}; !slices.Equal(left, want) {
			ginkgo.Fail(fmt.Sprintf("left %v, want %v", left, want))
		}
	})

	ginkgo.It("recommends the newest plugin compatible with both APIs", func() {
		current := manifest.Contracts{DesktopAPI: "1.0.0"}
		installed := &manifest.Manifest{ID: "desktop", Contracts: manifest.Contracts{DesktopAPI: "^1.0.0"}}
		version := func(number, api string) catalogue.Version {
			return catalogue.Version{
				Version: number, Desktop: true,
				Contracts: manifest.Contracts{DesktopAPI: api},
				Archives:  map[string]catalogue.Archive{catalogue.Platform: {}},
			}
		}
		const both = ">=1.0.0 <3.0.0"
		foreign := version("3.0.0", both)
		foreign.Archives = nil
		available := catalogue.Catalogue{Plugins: map[string][]catalogue.Version{
			"desktop": {version("1.10.0", both), version("2.0.0", "^2.0.0"), foreign, version("1.9.1", both)},
		}}
		issues := unsupportedAfter("2.0.0", []*manifest.Manifest{installed}, available, func(m *manifest.Manifest) []string {
			return m.Compatible(current)
		})
		Expect(issues).To(HaveLen(1))
		Expect(issues[0].Fix).To(Equal("1.10.0"))
	})
})
