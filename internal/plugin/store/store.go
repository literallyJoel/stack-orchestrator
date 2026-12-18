// Package store keeps installed plugin versions on disk. Files are stored once
// by content hash, so versions of a plugin (and different plugins) share
// everything that did not change, and the previous version stays available for
// rollback.
//
// Layout under <appDir>/plugins:
//
//	blobs/sha256/<hash>        file contents
//	versions/<id>/<version>.json   the version's file list
//	state.json                 enabled plugins, current and previous versions
package store

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	appstore "github.com/literallyJoel/stack-orchestrator/internal/store"
)

// File is one file of an installed version.
type File struct {
	Path string      `json:"path"`
	Hash string      `json:"hash"`
	Mode fs.FileMode `json:"mode"`
}

// Plugin is the stored state of one installed plugin.
type Plugin struct {
	Enabled  bool   `json:"enabled"`
	Version  string `json:"version"`
	Previous string `json:"previous,omitempty"`
}

// State maps plugin IDs to their stored state.
type State map[string]Plugin

// Store is the plugin store under one directory. Methods are safe to call
// concurrently from one process.
type Store struct {
	dir string
	mu  sync.RWMutex // keeps state, file lists and blobs consistent during updates
}

// Open returns the store at <appDir>/plugins. Nothing is created until Install.
func Open(appDir string) *Store {
	return &Store{dir: filepath.Join(appDir, "plugins")}
}

func (s *Store) statePath() string { return filepath.Join(s.dir, "state.json") }

func (s *Store) blobDir() string { return filepath.Join(s.dir, "blobs", "sha256") }

func (s *Store) blobPath(hash string) string { return filepath.Join(s.blobDir(), hash) }

func (s *Store) versionDir(id string) string { return filepath.Join(s.dir, "versions", id) }

func (s *Store) versionPath(id, version string) string {
	return filepath.Join(s.versionDir(id), version+".json")
}

func (s *Store) versionFiles(id, version string) ([]File, error) {
	var files []File
	if err := appstore.ReadJSON(s.versionPath(id, version), &files); err != nil {
		return nil, err
	}
	// Every installed archive contains at least plugin.json. A missing list
	// must stop collection before it can delete any of the version's blobs.
	if len(files) == 0 {
		return nil, fmt.Errorf("%s %s is not installed", id, version)
	}
	return files, nil
}

// State returns the stored state of every installed plugin.
func (s *Store) State() (State, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readState()
}

func (s *Store) readState() (State, error) {
	st := State{}
	return st, appstore.ReadJSON(s.statePath(), &st)
}

// update applies fn to the state and saves it while the caller holds mu.
func (s *Store) update(fn func(State) error) error {
	st, err := s.readState()
	if err != nil {
		return err
	}
	if err := fn(st); err != nil {
		return err
	}
	return appstore.WriteJSON(s.statePath(), st)
}

// Install verifies an archive against its catalogue checksum before letting
// the caller resolve dependencies from its manifest.
func (s *Store) Install(path, wantSHA256 string, prepare func(*manifest.Manifest) error) (id, version string, err error) {
	sum, err := fileSHA256(path)
	if err != nil {
		return "", "", err
	}
	if sum != strings.ToLower(wantSHA256) {
		return "", "", fmt.Errorf("%s: checksum is %s, want %s", path, sum, wantSHA256)
	}
	return s.InstallFile(path, prepare)
}

// InstallFile installs a trusted local archive. prepare runs before any
// changes and outside the lock, since it may install other plugins.
func (s *Store) InstallFile(archivePath string, prepare func(*manifest.Manifest) error) (id, version string, err error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = zr.Close() }()

	m, err := readManifest(&zr.Reader)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", archivePath, err)
	}
	if prepare != nil {
		if err := prepare(m); err != nil {
			return "", "", err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.readState()
	if err != nil {
		return "", "", err
	}
	if err := s.checkDependencies(st, m); err != nil {
		return "", "", err
	}
	files, err := s.storeFiles(&zr.Reader)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", archivePath, err)
	}
	if err := appstore.WriteJSON(s.versionPath(m.ID, m.Version), files); err != nil {
		return "", "", err
	}
	p := st[m.ID]
	var dropped string
	if p.Version != m.Version {
		dropped, p.Previous, p.Version = p.Previous, p.Version, m.Version
	}
	st[m.ID] = p
	if err := appstore.WriteJSON(s.statePath(), st); err != nil {
		return "", "", err
	}
	if dropped != "" && dropped != m.Version {
		if err := os.Remove(s.versionPath(m.ID, dropped)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", "", err
		}
	}
	return m.ID, m.Version, nil
}

// checkDependencies validates the set that would be current after an install
// or rollback. Missing dependencies are allowed until the plugin starts.
func (s *Store) checkDependencies(st State, candidate *manifest.Manifest) error {
	if len(candidate.Dependencies.Required) == 0 {
		return nil
	}
	all := []*manifest.Manifest{candidate}
	for id, plugin := range st {
		if id == candidate.ID {
			continue
		}
		m, err := s.manifest(id, plugin.Version)
		if err != nil {
			return err
		}
		all = append(all, m)
	}
	return manifest.CheckSet(all)
}

func (s *Store) currentVersion(id string) (string, error) {
	installed, err := s.readState()
	if err != nil {
		return "", err
	}
	plugin, ok := installed[id]
	if !ok {
		return "", fmt.Errorf("plugin %q is not installed", id)
	}
	return plugin.Version, nil
}

// CurrentManifest keeps a concurrent install or removal from changing the
// version between the state lookup and reading its files.
func (s *Store) CurrentManifest(id string) (*manifest.Manifest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	version, err := s.currentVersion(id)
	if err != nil {
		return nil, err
	}
	return s.manifest(id, version)
}

func (s *Store) Manifest(id, version string) (*manifest.Manifest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.manifest(id, version)
}

func (s *Store) manifest(id, version string) (*manifest.Manifest, error) {
	data, err := s.readFile(id, version, "plugin.json")
	if err != nil {
		return nil, err
	}
	return manifest.Parse(data)
}

func readManifest(zr *zip.Reader) (*manifest.Manifest, error) {
	f, err := zr.Open("plugin.json")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return manifest.Parse(data)
}

// storeFiles writes each regular file in the archive to the blob store, unless
// a blob with that hash is already there, and returns the file list. It stores
// nothing if a name would land outside the plugin's folder: archive/zip allows
// such names by default.
func (s *Store) storeFiles(zr *zip.Reader) ([]File, error) {
	for _, zf := range zr.File {
		if !filepath.IsLocal(zf.Name) {
			return nil, fmt.Errorf("%s: path leaves the plugin folder", zf.Name)
		}
	}
	var files []File
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		hash, err := s.storeBlob(zf)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", zf.Name, err)
		}
		files = append(files, File{Path: zf.Name, Hash: hash, Mode: zf.Mode().Perm()})
	}
	return files, nil
}

func (s *Store) storeBlob(zf *zip.File) (string, error) {
	src, err := zf.Open() // checks the archive's own CRC
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }()

	blobs := s.blobDir()
	if err := os.MkdirAll(blobs, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(blobs, ".tmp-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone already once renamed
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(tmp, h), src) // #nosec G110 -- Install checked the archive against the SHA-256 it was given.
	if err := errors.Join(copyErr, tmp.Chmod(0o400), tmp.Close()); err != nil {
		return "", err
	}
	hash := hex.EncodeToString(h.Sum(nil))
	return hash, os.Rename(tmp.Name(), s.blobPath(hash))
}

// Materialise builds the plugin version's folder at dst from the blob store.
// Files that are not executable are hard-linked, and so are read-only; where
// linking fails, and for executables, it copies.
func (s *Store) Materialise(id, version, dst string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, err := s.versionFiles(id, version)
	if err != nil {
		return err
	}
	for _, f := range files {
		target := filepath.Join(dst, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		blob := s.blobPath(f.Hash)
		if f.Mode&0o111 == 0 && os.Link(blob, target) == nil {
			continue
		}
		if err := copyFile(blob, target, f.Mode|0o600); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SetEnabled(id string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.update(func(st State) error {
		p, ok := st[id]
		if !ok {
			return fmt.Errorf("plugin %q is not installed", id)
		}
		p.Enabled = enabled
		st[id] = p
		return nil
	})
}

// ReadCurrentFile keeps a version change from dropping the file between
// selecting the installed version and reading its contents.
func (s *Store) ReadCurrentFile(id, path string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	version, err := s.currentVersion(id)
	if err != nil {
		return nil, err
	}
	return s.readFile(id, version, path)
}

func (s *Store) readFile(id, version, path string) ([]byte, error) {
	files, err := s.versionFiles(id, version)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.Path == path {
			return os.ReadFile(s.blobPath(f.Hash)) // #nosec G304 -- A blob path built from a stored hash.
		}
	}
	return nil, fmt.Errorf("%s %s has no %s: %w", id, version, path, fs.ErrNotExist)
}

// Remove uninstalls the plugin, with its previous version, and deletes the
// files nothing else uses. A running plugin must be stopped first.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.update(func(st State) error {
		if _, ok := st[id]; !ok {
			return fmt.Errorf("plugin %q is not installed", id)
		}
		delete(st, id)
		return nil
	})
	if err != nil {
		return err
	}
	if err := os.RemoveAll(s.versionDir(id)); err != nil {
		return err
	}
	return s.gc()
}

// Rollback makes the plugin's previous version current, and the version it
// leaves its previous one, so a second call undoes the first.
func (s *Store) Rollback(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.update(func(st State) error {
		p, ok := st[id]
		if !ok || p.Previous == "" {
			return fmt.Errorf("plugin %q has no previous version", id)
		}
		previous, err := s.manifest(id, p.Previous)
		if err != nil {
			return err
		}
		if err := s.checkDependencies(st, previous); err != nil {
			return err
		}
		p.Version, p.Previous = p.Previous, p.Version
		st[id] = p
		return nil
	})
}

// GC removes blobs that no kept version lists.
func (s *Store) GC() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gc()
}

func (s *Store) gc() error {
	// Only a saved empty inventory means all blobs can go. On a store
	// with no state file, readState would return the same empty map.
	var st State
	if err := appstore.ReadJSON(s.statePath(), &st); err != nil || st == nil {
		return err
	}
	used := map[string]bool{}
	for id, plugin := range st {
		versions := []string{plugin.Version}
		if plugin.Previous != "" {
			versions = append(versions, plugin.Previous)
		}
		for _, version := range versions {
			files, err := s.versionFiles(id, version)
			if err != nil {
				return err
			}
			for _, f := range files {
				used[f.Hash] = true
			}
		}
	}
	blobs := s.blobDir()
	entries, err := os.ReadDir(blobs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if !used[e.Name()] {
			errs = append(errs, os.Remove(filepath.Join(blobs, e.Name())))
		}
	}
	return errors.Join(errs...)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- The caller chooses the archive to install.
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src) // #nosec G304 -- src is a blob path built from a stored hash.
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) // #nosec G304 -- dst is inside the folder the caller chose.
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	return errors.Join(copyErr, out.Close())
}
