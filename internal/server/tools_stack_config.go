package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
)

func (t *coreTools) stackConfigGet(_ context.Context, args map[string]any) (any, error) {
	_, _, st, err := t.selectedStack(args)
	return st, err
}

func (t *coreTools) stackConfigUpdate(ctx context.Context, args map[string]any) (any, error) {
	root, settings, err := t.d.settings()
	if err != nil {
		return nil, err
	}
	if raw, exists := args["create"]; exists {
		if _, ok := raw.(bool); !ok {
			return nil, errors.New("create must be a boolean")
		}
	}
	if raw, exists := args["stack"]; exists {
		if _, ok := raw.(string); !ok {
			return nil, errors.New("stack must be a string")
		}
	}
	creating := argBool(args, "create")
	id := argString(args, "stack")
	if !creating && id == "" {
		id = settings.ActiveStackID
	}
	if creating && id == "" {
		id = settings.NewStackID(argString(args, "name"))
	}
	if id == "" {
		return nil, errors.New("name a stack or select an active stack first")
	}
	previous, findErr := settings.FindStack(id)
	if creating && findErr == nil {
		return nil, fmt.Errorf("stack %q already exists", id)
	}
	if !creating && findErr != nil {
		return nil, findErr
	}

	// Apply only supplied keys. Arrays and service mappings are replaced
	// when supplied, including an explicitly empty list or mapping.
	fields := map[string]json.RawMessage{}
	base, err := json.Marshal(previous)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(base, &fields); err != nil {
		return nil, err
	}
	fields["id"], _ = json.Marshal(id)
	changes := 0
	for key, value := range args {
		if key == "stack" || key == "create" {
			continue
		}
		if _, ok := coreapi.StackConfigSchema["properties"].(map[string]any)[key]; !ok {
			return nil, fmt.Errorf("unknown stack field %q", key)
		}
		changes++
		if value == nil {
			return nil, fmt.Errorf("%s cannot be null", key)
		}
		fields[key], err = json.Marshal(value)
		if err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	var candidate config.Stack
	if err := json.Unmarshal(data, &candidate); err != nil {
		return nil, fmt.Errorf("invalid stack configuration: %w", err)
	}
	var saved config.Stack
	if _, editingChecks := args["checks"]; !creating && changes == 1 && editingChecks {
		saved, err = t.d.setChecks(root, id, candidate.Checks, &previous.Checks)
	} else {
		saved, err = t.d.saveStack(ctx, root, candidate, func(current *config.Settings) error {
			now, err := current.FindStack(id)
			if (creating && err == nil) || (!creating && (err != nil || !reflect.DeepEqual(now, previous))) {
				return fmt.Errorf("stack %q changed while this update was being validated; read it again and retry", id)
			}
			return nil
		})
	}
	if err != nil {
		return nil, err
	}
	return saved, nil
}

func (t *coreTools) stackSelect(_ context.Context, args map[string]any) (any, error) {
	id, err := requireArg(args, "stack")
	if err != nil {
		return nil, err
	}
	if err := (&SettingsService{d: t.d}).SetActiveStack(id); err != nil {
		return nil, err
	}
	return map[string]string{"activeStack": id}, nil
}

func (t *coreTools) workspaceSet(_ context.Context, args map[string]any) (any, error) {
	path, err := requireArg(args, "path")
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("workspace path must be absolute")
	}
	if err := (&SettingsService{d: t.d}).SetWorkspaceRoot(path); err != nil {
		return nil, err
	}
	return map[string]string{"workspaceRoot": path}, nil
}
