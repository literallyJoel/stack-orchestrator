// Package review formats approval prompts and their audit records.
package review

import (
	"crypto/rand"
	"encoding/base64"
)

// NewID returns a random ID for a request or a session.
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
