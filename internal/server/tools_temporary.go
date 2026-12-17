package server

import (
	"context"
	"errors"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// overlayStartTemporary creates a temporary overlay with the configuration an
// agent gave, and runs the stack from it. The result carries its id, which
// temporary_overlay_end and overlay_list name it by.
func (t *coreTools) overlayStartTemporary(ctx context.Context, args map[string]any) (any, error) {
	repos, env, err := overlayArgs(args)
	if err != nil {
		return nil, err
	}
	id, info, err := (&OverlayService{d: t.d}).startTemporary(argString(args, "name"), repos, env, identity.CallerFrom(ctx))
	result, err := t.jobResult(info, err)
	if err != nil {
		return nil, err
	}
	out := result.(map[string]any)
	out["id"] = id
	out["next"] = "Call job_wait with id " + info.ID + " to wait for it to start. When you are done, call temporary_overlay_end with id " + id + "."
	return out, nil
}

// overlayEndTemporary ends a temporary overlay without touching local changes:
// discarding or stashing them is the user's choice, made in the app.
func (t *coreTools) overlayEndTemporary(_ context.Context, args map[string]any) (any, error) {
	overlays := &OverlayService{d: t.d}
	id := argString(args, "id")
	if id == "" {
		_, set, err := t.d.settings()
		if err != nil {
			return nil, err
		}
		active, _ := set.LookupOverlay(set.ActiveOverlayID)
		if active.Temporary == nil {
			return nil, errors.New("no temporary overlay is running. Pass the id of the one to end")
		}
		id = active.ID
	}
	return t.jobResult(overlays.EndTemporary(id, workspace.RemoveClean, nil))
}
