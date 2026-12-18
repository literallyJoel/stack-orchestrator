// Package shell quotes values for POSIX shell command lines.
package shell

import "strings"

// Quote returns s as one shell word that the shell reads back unchanged.
func Quote(s string) string {
	return `'` + strings.ReplaceAll(s, `'`, `'\''`) + `'`
}

// Join returns argv as a shell command line that runs it.
func Join(argv []string) string {
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		quoted[i] = Quote(arg)
	}
	return strings.Join(quoted, " ")
}
