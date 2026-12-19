package fspath

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Within reports whether path is dir or lies inside it.
func Within(path, dir string) bool {
	_, ok := Relative(path, dir)
	return ok
}

// Relative returns the path relative to dir if path is dir or a descendant.
func Relative(path, dir string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Real also resolves an existing parent's symlinks when comparing a missing
// checkout with the absolute path recorded by Git.
func Real(path string) string {
	path = filepath.Clean(path)
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	if parent := filepath.Dir(path); errors.Is(err, os.ErrNotExist) && parent != path {
		return filepath.Join(Real(parent), filepath.Base(path))
	}
	return path
}

// ValidateComponent accepts one directory name as it may appear in saved settings.
func ValidateComponent(name string) error {
	if !filepath.IsLocal(name) || name == "." || filepath.Base(name) != name || strings.ContainsAny(name, "\\\x00") {
		return fmt.Errorf("%q must be a single directory name", name)
	}
	return nil
}
