package server

import (
	"errors"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
)

func (s *SettingsService) SetTags(kind, stackID, id string, tags []string) (map[string][]string, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("an item ID is required")
	}
	root, err := s.d.root()
	if err != nil {
		return nil, err
	}
	var updated map[string][]string
	err = s.d.updateSettings(root, func(set *config.Settings) error {
		var err error
		updated, err = set.SetTags(kind, id, tags)
		return err
	})
	return updated, err
}
