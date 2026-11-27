// Package shell quotes values for POSIX shell command lines.
package shell

import "strings"

// Quote returns s as one shell word that the shell reads back unchanged.
func Quote(s string) string {
	return `'` + strings.ReplaceAll(s, `'`, `'\''`) + `'`
}
