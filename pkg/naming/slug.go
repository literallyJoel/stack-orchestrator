// Package naming turns free text into identifiers that are safe for paths and
// compose project names.
package naming

import (
	"regexp"
	"strconv"
	"strings"
)

var unsafe = regexp.MustCompile(`[^a-z0-9._-]+`)

// Slug lower-cases s and replaces anything outside [a-z0-9._-] with a hyphen.
// Slashes become "--" so branch names keep their structure in directory names.
func Slug(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "/", "--"))
	return strings.Trim(unsafe.ReplaceAllString(s, "-"), "-")
}

// PullRequestBranch is the local branch the host fetches a pull
// request into.
func PullRequestBranch(number int) string { return "pr/" + strconv.Itoa(number) }
