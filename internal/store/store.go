// Package store reads JSON settings and atomically replaces files.
package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ReadJSON decodes the file at path into v. A missing file leaves v untouched
// and is not an error.
func ReadJSON(path string, v any) error {
	b, err := os.ReadFile(path) // #nosec G304 -- Reads the settings file selected by the caller; workspace and app settings locations can be configured.
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

func WriteJSON(path string, v any) error {
	return WriteJSONFile(path, v, 0o600)
}

func WriteJSONFile(path string, v any, perm os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, append(b, '\n'), perm)
}

// WriteFile atomically replaces path. An existing regular file keeps any
// tighter permissions. Replacement never follows the destination's symlink.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	info, err := root.Lstat(name)
	switch {
	case err == nil && info.Mode().IsRegular():
		perm &= info.Mode().Perm()
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	}
	tmp := ".orchestrator-" + rand.Text() + ".tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	if err := root.Rename(tmp, name); err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	return nil
}
