package config

import (
	"fmt"
	"strings"
)

func (s *Settings) SetTags(kind, id string, tags []string) (map[string][]string, error) {
	switch kind {
	case "repos":
		s.RepoTags = assignTags(s.RepoTags, id, tags)
		return s.RepoTags, nil
	case "overlays":
		s.OverlayTags = assignTags(s.OverlayTags, id, tags)
		return s.OverlayTags, nil
	default:
		return nil, fmt.Errorf("unknown tag category %q", kind)
	}
}

func (s *Stack) SetServiceTags(service string, tags []string) map[string][]string {
	s.ServiceTags = assignTags(s.ServiceTags, service, tags)
	return s.ServiceTags
}

func assignTags(items map[string][]string, id string, tags []string) map[string][]string {
	if items == nil {
		items = make(map[string][]string)
	}
	var paths []string
	seen := map[string]bool{}
	for _, tag := range tags {
		var parts []string
		for _, part := range strings.Split(tag, "/") {
			if part = strings.TrimSpace(part); part != "" {
				parts = append(parts, part)
			}
		}
		path := strings.Join(parts, "/")
		if path != "" && !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		delete(items, id)
	} else {
		items[id] = paths
	}
	return items
}
