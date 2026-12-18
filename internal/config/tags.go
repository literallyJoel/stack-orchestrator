package config

import (
	"cmp"
	"fmt"
	"strings"
)

// Tags returns a writable collection for one kind of item. Check tags are
// stored per stack, outside the definitions that determine report freshness.
func (s *Settings) Tags(kind, stackID string) (map[string][]string, error) {
	switch kind {
	case "repos":
		if s.RepoTags == nil {
			s.RepoTags = map[string][]string{}
		}
		return s.RepoTags, nil
	case "overlays":
		if s.OverlayTags == nil {
			s.OverlayTags = map[string][]string{}
		}
		return s.OverlayTags, nil
	case "checks":
		stackID = cmp.Or(stackID, s.ActiveStackID)
		if _, err := s.FindStack(stackID); err != nil {
			return nil, err
		}
		if s.CheckTags == nil {
			s.CheckTags = map[string]map[string][]string{}
		}
		if s.CheckTags[stackID] == nil {
			s.CheckTags[stackID] = map[string][]string{}
		}
		return s.CheckTags[stackID], nil
	default:
		return nil, fmt.Errorf("unknown tag category %q", kind)
	}
}

// TagEdit only changes paths the user added or removed. Another client
// may have changed the other paths while the editor was open.
type TagEdit struct {
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

func (edit TagEdit) Apply(current []string) []string {
	removed := make(map[string]bool, len(edit.Remove))
	for _, path := range tagPaths(edit.Remove) {
		removed[path] = true
	}
	kept := make([]string, 0, len(current)+len(edit.Add))
	for _, path := range tagPaths(current) {
		if !removed[path] {
			kept = append(kept, path)
		}
	}
	return append(kept, edit.Add...)
}

func (s *Settings) UpdateTags(kind, stackID, id string, update func([]string) []string) (map[string][]string, error) {
	items, err := s.Tags(kind, stackID)
	if err != nil {
		return nil, err
	}
	assignTags(items, id, update(items[id]))
	if kind == "checks" && len(items) == 0 {
		delete(s.CheckTags, cmp.Or(stackID, s.ActiveStackID))
	}
	return items, nil
}

func (s *Stack) UpdateServiceTags(service string, update func([]string) []string) map[string][]string {
	s.ServiceTags = assignTags(s.ServiceTags, service, update(s.ServiceTags[service]))
	return s.ServiceTags
}

func assignTags(items map[string][]string, id string, tags []string) map[string][]string {
	if items == nil {
		items = make(map[string][]string)
	}
	paths := tagPaths(tags)
	if len(paths) == 0 {
		delete(items, id)
	} else {
		items[id] = paths
	}
	return items
}

func tagPaths(tags []string) []string {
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
	return paths
}
