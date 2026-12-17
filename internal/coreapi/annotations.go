package coreapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// AnnotationsChangedEvent tells the apps that an annotation changed.
const AnnotationsChangedEvent = "annotations.changed"

// ItemRef names a core item that annotations attach to. Overlays are the only
// kind so far.
type ItemRef protocol.ItemRef

// AnnotationChange is the data of AnnotationsChangedEvent. Value is null when
// the annotation was deleted.
type AnnotationChange struct {
	Item  ItemRef         `json:"item"`
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

func overlayID(item ItemRef) (string, error) {
	if item.Kind != "overlay" {
		return "", fmt.Errorf("annotations attach to overlays, not %q", item.Kind)
	}
	return item.ID, nil
}

// getAnnotation returns any plugin's annotation, or null when there is none.
func (a *API) getAnnotation(ctx context.Context, item ItemRef, key string) (json.RawMessage, error) {
	if _, err := a.requireCapability(ctx, "annotations"); err != nil {
		return nil, err
	}
	id, err := overlayID(item)
	if err != nil {
		return nil, err
	}
	root, err := a.workspace()
	if err != nil {
		return nil, err
	}
	set, err := config.LoadSettings(root)
	if err != nil {
		return nil, err
	}
	o, err := set.FindOverlay(id)
	return o.Annotations[key], err
}

func (a *API) setAnnotation(ctx context.Context, item ItemRef, key string, value json.RawMessage) error {
	if value == nil {
		return errors.New("an annotation needs a value; use annotations.delete to remove it")
	}
	return a.writeAnnotation(ctx, item, key, value)
}

func (a *API) deleteAnnotation(ctx context.Context, item ItemRef, key string) error {
	return a.writeAnnotation(ctx, item, key, nil)
}

// writeAnnotation sets the key to value, or deletes it when value is nil. The
// calling plugin may write only keys its manifest declares.
func (a *API) writeAnnotation(ctx context.Context, item ItemRef, key string, value json.RawMessage) error {
	m, err := a.requireCapability(ctx, "annotations")
	if err != nil {
		return err
	}
	schema, declared := m.Annotations[key]
	if !declared {
		return &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("the %s plugin does not declare the annotation %s", m.ID, key)}
	}
	if value != nil {
		if err := validateAnnotation(key, schema, value); err != nil {
			return err
		}
	}
	id, err := overlayID(item)
	if err != nil {
		return err
	}
	root, err := a.workspace()
	if err != nil {
		return err
	}
	err = overlay.Define(root, id, func(o *config.Overlay, exists bool) error {
		if !exists {
			return fmt.Errorf("overlay %q not found", id)
		}
		switch {
		case value == nil:
			delete(o.Annotations, key)
		case o.Annotations == nil:
			o.Annotations = map[string]json.RawMessage{key: value}
		default:
			o.Annotations[key] = value
		}
		return nil
	})
	// The change is saved even when only the overlay's recovery record failed.
	if _, partial := errors.AsType[*overlay.RecoveryRecordError](err); err != nil && !partial {
		return err
	}
	a.emit(AnnotationsChangedEvent, AnnotationChange{Item: item, Key: key, Value: value})
	return nil
}

func validateAnnotation(key string, schema, value json.RawMessage) error {
	compiled, err := manifest.CompileSchema(schema)
	if err != nil {
		return fmt.Errorf("%s schema: %w", key, err)
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(value))
	if err != nil {
		return err
	}
	return compiled.Validate(v)
}
