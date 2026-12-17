// Package chunk holds the rule for checking a plugin's UI chunk, which the
// desktop app and the web plugin both fetch from the server by its SHA-256.
package chunk

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
)

// Resolve accepts only a digest listed in the bundle. Desktop clients use
// the digest as a cache filename before they can verify the contents.
func Resolve(bundle map[string]string, name string) (string, error) {
	hash, ok := bundle[name]
	if !ok {
		return "", fs.ErrNotExist
	}
	if sum, err := hex.DecodeString(hash); err != nil || len(sum) != sha256.Size {
		return "", fmt.Errorf("the server lists %q as a SHA-256 (for %s)", hash, name)
	}
	return hash, nil
}

// Verify reports whether data has the SHA-256 hash.
func Verify(hash string, data []byte) error {
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != hash {
		return fmt.Errorf("the chunk from the server does not match its SHA-256 %s", hash)
	}
	return nil
}
