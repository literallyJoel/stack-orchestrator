package server

import (
	"context"
	"encoding/json"
	"errors"
)

func (t *coreTools) tagsGet(_ context.Context, args map[string]any) (any, error) {
	kind, err := requireArg(args, "kind")
	if err != nil {
		return nil, err
	}
	_, settings, err := t.d.settings()
	if err != nil {
		return nil, err
	}
	return settings.Tags(kind, argString(args, "stack"))
}

func (t *coreTools) tagsSet(_ context.Context, args map[string]any) (any, error) {
	kind, err := requireArg(args, "kind")
	if err != nil {
		return nil, err
	}
	id, err := requireArg(args, "id")
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(args["tags"])
	if err != nil {
		return nil, err
	}
	var tags []string
	if err := json.Unmarshal(raw, &tags); err != nil || tags == nil {
		return nil, errors.New("tags must be an array of strings")
	}
	updated, err := (&SettingsService{d: t.d}).SetTags(kind, argString(args, "stack"), id, tags)
	if err != nil {
		return nil, err
	}
	return updated, nil
}
