package coreapi

import (
	"context"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

func (a *API) setSettings(ctx context.Context, values map[string]any) error {
	return a.settings.Set(identity.CallerFrom(ctx).PluginID(), values)
}

// requireCapability returns the manifest of the calling plugin, which must
// have declared capability.
func (a *API) requireCapability(ctx context.Context, capability string) (*manifest.Manifest, error) {
	id := identity.CallerFrom(ctx).PluginID()
	m, err := a.settings.Manifest(id)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(m.Capabilities, capability) {
		return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("the %s plugin has not declared the %s capability", id, capability)}
	}
	return m, nil
}

// RequireCapability fails with code 3 unless the calling plugin declared
// capability, for core API methods served outside this package.
func (a *API) RequireCapability(ctx context.Context, capability string) error {
	_, err := a.requireCapability(ctx, capability)
	return err
}

func (a *API) getSecret(ctx context.Context, name string) (*string, error) {
	m, err := a.requireCapability(ctx, "secrets")
	if err != nil {
		return nil, err
	}
	return a.settings.Secret(m.ID, name)
}

func (a *API) setSecret(ctx context.Context, name, value string) error {
	m, err := a.requireCapability(ctx, "secrets")
	if err != nil {
		return err
	}
	return a.settings.SetSecret(m.ID, name, value)
}

func (a *API) deleteSecret(ctx context.Context, name string) error {
	m, err := a.requireCapability(ctx, "secrets")
	if err != nil {
		return err
	}
	return a.settings.DeleteSecret(m.ID, name)
}
