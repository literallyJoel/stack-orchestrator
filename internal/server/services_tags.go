package server

import (
	"errors"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
)

func (s *SettingsService) SetTags(kind, stackID, id string, tags []string) (map[string][]string, error) {
	return s.updateTags(kind, stackID, id, func([]string) []string { return tags })
}

func (s *SettingsService) EditTags(kind, stackID, id string, edit config.TagEdit) (map[string][]string, error) {
	return s.updateTags(kind, stackID, id, edit.Apply)
}

func (s *SettingsService) updateTags(kind, stackID, id string, update func([]string) []string) (map[string][]string, error) {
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
		updated, err = set.UpdateTags(kind, stackID, id, update)
		return err
	})
	return updated, err
}
