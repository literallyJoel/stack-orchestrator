package pluginsdk

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

var errNotConnected = errors.New("the plugin is not connected to the core yet")

// Core calls the core API (docs/plugins/core-api.md). It works once Run has
// connected, which is before any of the plugin's methods can be called.
type Core struct {
	peer atomic.Pointer[rpc.Peer]
}

// ItemRef names a core item that annotations attach to.
type ItemRef protocol.ItemRef

// Overlay refers to the overlay with the given ID.
func Overlay(id string) ItemRef { return ItemRef{Kind: "overlay", ID: id} }

// Call calls a method with positional arguments and decodes its result into
// result, which may be nil: another plugin's method, "<id>.<Method>", of a
// plugin the manifest lists in dependencies, or a core API method.
func (c *Core) Call(ctx context.Context, method string, result any, args ...any) error {
	peer := c.peer.Load()
	if peer == nil {
		return errNotConnected
	}
	return peer.Call(ctx, method, result, args...)
}

// SetSettings replaces the plugin's settings (settings.set). A secret left out
// keeps its stored value.
func (c *Core) SetSettings(ctx context.Context, values map[string]any) error {
	return c.Call(ctx, "settings.set", nil, values)
}

// GetSecret returns a secret the plugin stored, or "" when there is none
// (needs the secrets capability).
func (c *Core) GetSecret(ctx context.Context, name string) (string, error) {
	var value *string
	if err := c.Call(ctx, "secrets.get", &value, name); err != nil || value == nil {
		return "", err
	}
	return *value, nil
}

// SetSecret stores a secret (needs the secrets capability).
func (c *Core) SetSecret(ctx context.Context, name, value string) error {
	return c.Call(ctx, "secrets.set", nil, name, value)
}

// DeleteSecret removes a secret (needs the secrets capability).
func (c *Core) DeleteSecret(ctx context.Context, name string) error {
	return c.Call(ctx, "secrets.delete", nil, name)
}

// OpenURL asks the connected apps to open an http or https page.
func (c *Core) OpenURL(ctx context.Context, url string) error {
	return c.Call(ctx, "clients.openURL", nil, url)
}

// WatchEvents makes the core send the plugin each broadcast named in names, as
// an event of the same name, in place of the names it watched before; no names
// stops it. Handle them with OnEvent (needs the events capability).
func (c *Core) WatchEvents(ctx context.Context, names ...string) error {
	return c.Call(ctx, "events.watch", nil, names)
}

// Annotation returns the annotation at key on the item, or JSON null when there is
// none (needs the annotations capability).
func (c *Core) Annotation(ctx context.Context, item ItemRef, key string) (json.RawMessage, error) {
	var value json.RawMessage
	err := c.Call(ctx, "annotations.get", &value, item, key)
	return value, err
}

// SetAnnotation sets one of the plugin's own annotation keys (needs the
// annotations capability).
func (c *Core) SetAnnotation(ctx context.Context, item ItemRef, key string, value any) error {
	return c.Call(ctx, "annotations.set", nil, item, key, value)
}

// DeleteAnnotation removes one of the plugin's own annotation keys (needs the
// annotations capability).
func (c *Core) DeleteAnnotation(ctx context.Context, item ItemRef, key string) error {
	return c.Call(ctx, "annotations.delete", nil, item, key)
}

// Forward calls a method of the server or of a plugin on behalf of the web
// user, who becomes the call's caller in the core (needs the forwardCalls
// capability). args are the call's positional arguments.
func (c *Core) Forward(ctx context.Context, user, method string, args []json.RawMessage) (json.RawMessage, error) {
	var result json.RawMessage
	err := c.Call(ctx, "forward.call", &result, user, method, args)
	return result, err
}

// Contributors returns the running plugins to call for one of the plugin's own
// extension points (points.contributors).
func (c *Core) Contributors(ctx context.Context, point string) ([]string, error) {
	var ids []string
	err := c.Call(ctx, "points.contributors", &ids, point)
	return ids, err
}

// CallContributor makes one of the calls of the plugin's own extension point,
// "<point>.<Call>", to a plugin Contributors lists (points.call).
func (c *Core) CallContributor(ctx context.Context, plugin, method string, result any, args ...any) error {
	return c.Call(ctx, "points.call", result, plugin, method, args)
}

// Alongside is a service's containers, by full ID, around StartAlongside.
type Alongside struct {
	Old []string `json:"old"`
	New []string `json:"new"`
}

// StartAlongside starts new containers of the service next to its running
// ones, writing its output into the job (needs the compose capability).
func (c *Core) StartAlongside(ctx context.Context, stackID, service, job string) (Alongside, error) {
	var out Alongside
	err := c.Call(ctx, "compose.startAlongside", &out, stackID, service, job)
	return out, err
}

// WaitHealthy waits until the containers are healthy, or running when they
// have no health check (needs the compose capability).
func (c *Core) WaitHealthy(ctx context.Context, stackID string, containers []string, timeout time.Duration) error {
	return c.Call(ctx, "compose.waitHealthy", nil, stackID, containers, int(timeout.Seconds()))
}

// StopContainers stops and removes the stack's containers, writing its output
// into the job (needs the compose capability).
func (c *Core) StopContainers(ctx context.Context, stackID string, containers []string, job string) error {
	return c.Call(ctx, "compose.stopContainers", nil, stackID, containers, job)
}

// RunOneOff runs command in a throwaway container of the service, writing its
// output into the job (needs the compose capability).
func (c *Core) RunOneOff(ctx context.Context, stackID, service string, command []string, job string) error {
	return c.Call(ctx, "compose.runOneOff", nil, stackID, service, command, job)
}

// ReportSwap tells the core the swap running in the job reached a swap.*
// point. It fails with the reason when a gate there refuses, and the swap
// should then stop.
func (c *Core) ReportSwap(ctx context.Context, job, point string) error {
	return c.Call(ctx, "swap.report", nil, job, point)
}

// Checkout fetches the stack's repos and checks out ref in each, writing its
// output into the job, and returns the commit each repo is at, by repo (needs
// the stacks capability).
func (c *Core) Checkout(ctx context.Context, stackID, ref, job string) (map[string]string, error) {
	var commits map[string]string
	err := c.Call(ctx, "stacks.checkout", &commits, stackID, ref, job)
	return commits, err
}

// Build builds the stack's images inside the job (needs the stacks
// capability).
func (c *Core) Build(ctx context.Context, stackID, job string) error {
	return c.Call(ctx, "stacks.buildInJob", nil, stackID, job)
}

// Up starts the stack inside the job as the app's Start does, with its swap
// strategies and gates (needs the stacks capability).
func (c *Core) Up(ctx context.Context, stackID, job string) error {
	return c.Call(ctx, "stacks.upInJob", nil, stackID, job)
}

// Images returns the image, by ID, each running service the stack builds runs
// now, by service (needs the stacks capability).
func (c *Core) Images(ctx context.Context, stackID string) (map[string]string, error) {
	var images map[string]string
	err := c.Call(ctx, "stacks.images", &images, stackID)
	return images, err
}

// TagImages names each image, by service, after the service's image at tag,
// or as the image the next start runs when tag is "" (needs the stacks
// capability).
func (c *Core) TagImages(ctx context.Context, stackID string, images map[string]string, tag, job string) error {
	return c.Call(ctx, "stacks.tagImages", nil, stackID, images, tag, job)
}
