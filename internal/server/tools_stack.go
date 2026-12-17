package server

import (
	"context"
	"errors"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
)

func (t *coreTools) selectedStack(args map[string]any) (string, config.Settings, config.Stack, error) {
	id := argString(args, "stack")
	root, set, stack, err := t.d.stackOrActive(id)
	if root != "" && id == "" && set.ActiveStackID == "" {
		return root, set, stack, errors.New("no stack is active; name one with the stack argument")
	}
	return root, set, stack, err
}

func (t *coreTools) selectedRuntime(args map[string]any) (running, error) {
	root, set, stack, err := t.selectedStack(args)
	if err != nil {
		return running{}, err
	}
	return stackRuntime(root, set, stack)
}

func (t *coreTools) stackDescribe(ctx context.Context, args map[string]any) (any, error) {
	r, err := t.selectedRuntime(args)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	st := r.stack
	svcs, err := r.services(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": st.ID, "name": st.Name, "composeFiles": st.ComposeFiles, "profiles": st.Profiles,
		"envFile": compose.EnvFile(overlay.BaseProject(st)), "services": svcs,
	}, nil
}

func (t *coreTools) envRequirements(_ context.Context, args map[string]any) (any, error) {
	_, set, st, err := t.selectedStack(args)
	if err != nil {
		return nil, err
	}
	inOverlay := map[string]bool{}
	for _, o := range set.Overlays {
		for k := range o.Env {
			inOverlay[k] = true
		}
	}
	type variable struct {
		compose.Variable
		InOverlay bool `json:"inOverlay"`
	}
	out := []variable{}
	for _, v := range compose.Variables(overlay.BaseProject(st)) {
		out = append(out, variable{v, inOverlay[v.Name]})
	}
	return map[string]any{"stack": st.ID, "variables": out, "note": "Names only. A variable with no default and no value needs one in the overlay env or the env file."}, nil
}

func (t *coreTools) stackRestart(ctx context.Context, args map[string]any) (any, error) {
	svc, err := requireArg(args, "service")
	if err != nil {
		return nil, err
	}
	return t.stackJob(restartAction(svc))(ctx, args)
}

func (t *coreTools) stackStatus(ctx context.Context, args map[string]any) (any, error) {
	r, err := t.selectedRuntime(args)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return r.status(ctx)
}

func (t *coreTools) stackJob(action stackAction) toolHandler {
	return func(_ context.Context, args map[string]any) (any, error) {
		return t.jobResult(action.start(t.d, func() (running, error) { return t.selectedRuntime(args) }))
	}
}
