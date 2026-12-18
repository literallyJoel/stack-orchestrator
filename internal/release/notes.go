package release

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
)

// Note is one published version's changelog, as written by release-please.
type Note struct {
	Version string `json:"version"`
	Date    string `json:"date"`
	URL     string `json:"url"`
	Body    string `json:"body"`
}

type publishedRelease struct {
	Tag        string `json:"tag_name"`
	Published  string `json:"published_at"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// Notes returns the stable releases after from through to, newest first.
// An empty plugin selects the app. The desktop and the web server both read
// the same list, including when several versions have been skipped.
func (c Client) Notes(ctx context.Context, plugin, from, to string) ([]Note, error) {
	start, err := semver.StrictNewVersion(strings.TrimPrefix(from, "v"))
	if err != nil {
		return nil, err
	}
	end, err := semver.StrictNewVersion(strings.TrimPrefix(to, "v"))
	if err != nil {
		return nil, err
	}
	notes := []Note{}
	if !end.GreaterThan(start) {
		return notes, nil
	}
	prefix := tagPrefix(plugin)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	versions := make(map[string]*semver.Version)
	for page := 1; ; page++ {
		releases, err := c.releasePage(ctx, page)
		if err != nil {
			return nil, err
		}
		for _, r := range releases {
			if r.Draft || r.Prerelease {
				continue
			}
			v := stableTag(r.Tag, prefix)
			if v == nil {
				continue
			}
			number := v.String()
			if !v.GreaterThan(start) || v.GreaterThan(end) || versions[number] != nil {
				continue
			}
			versions[number] = v
			date, _, _ := strings.Cut(r.Published, "T")
			notes = append(notes, Note{Version: number, Date: date, URL: c.PageURL(r.Tag), Body: r.Body})
		}
		// GitHub orders by creation time. A patch to an older series can
		// appear before the releases we need.
		if len(releases) < pageSize {
			break
		}
	}
	slices.SortFunc(notes, func(a, b Note) int { return versions[b.Version].Compare(versions[a.Version]) })
	return notes, nil
}

const pageSize = 100

func (c Client) releasePage(ctx context.Context, page int) ([]publishedRelease, error) {
	url := fmt.Sprintf("%s/repos/%s/releases?per_page=%d&page=%d", c.API, Repo, pageSize, page)
	body, err := Get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	var releases []publishedRelease
	err = json.NewDecoder(io.LimitReader(body, 16<<20)).Decode(&releases)
	return releases, err
}
