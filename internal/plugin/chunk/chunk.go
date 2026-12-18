// Package chunk holds the rule for checking a plugin's UI chunk, which the
// desktop app and the web plugin both fetch from the server by its SHA-256.
package chunk

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// CheckHash reports whether hash can name a chunk: a hex SHA-256.
func CheckHash(hash string) error {
	if sum, err := hex.DecodeString(hash); err != nil || len(sum) != sha256.Size {
		return fmt.Errorf("the server lists %q as a SHA-256", hash)
	}
	return nil
}

// Verify reports whether data has the SHA-256 hash.
func Verify(hash string, data []byte) error {
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != hash {
		return fmt.Errorf("the chunk from the server does not match its SHA-256 %s", hash)
	}
	return nil
}
