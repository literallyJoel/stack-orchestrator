package t3

import (
	"net/url"
	"regexp"
	"strings"
)

// ThreadRef identifies a thread in a T3 Code environment.
type ThreadRef struct {
	EnvironmentID string `json:"environmentId"`
	ThreadID      string `json:"threadId"`
}

var threadLink = regexp.MustCompile(`t3-thread://v2/([A-Za-z0-9_-]+)/([A-Za-z0-9_-]+)`)

// ParseThreadLink reads a thread link as T3 Code gives it to agents, such as
// t3-thread://v2/<environment>/<thread>, alone or inside a Markdown link.
func ParseThreadLink(link string) (ThreadRef, bool) {
	m := threadLink.FindStringSubmatch(link)
	if m == nil {
		return ThreadRef{}, false
	}
	return ThreadRef{EnvironmentID: m[1], ThreadID: m[2]}, true
}

// ThreadURL is the page that shows the thread in T3 Code's web app.
func ThreadURL(baseURL string, ref ThreadRef) string {
	return strings.TrimRight(baseURL, "/") + "/threads/" + url.PathEscape(ref.EnvironmentID) + "/" + url.PathEscape(ref.ThreadID)
}
