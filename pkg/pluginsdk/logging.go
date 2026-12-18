package pluginsdk

import (
	"context"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
)

// ProvideLogs serves core.logSource. Return the newest matching entries up to
// the requested limit. The handler must be read-only and safe for viewers.
func (p *Plugin) ProvideLogs(read func(context.Context, logging.Request) ([]logging.Entry, error)) {
	p.Handle(logging.EntriesMethod, read)
}

// LogScope resolves a stack without granting a viewer the tools capability.
func (c *Core) LogScope(ctx context.Context, stack string) (logging.Scope, error) {
	var scope logging.Scope
	err := c.Call(ctx, "logging.scope", &scope, stack)
	return scope, err
}

// LogEntries reads all running sources. A single failed source appears in
// Unavailable and does not discard other plugins' entries.
func (c *Core) LogEntries(ctx context.Context, req logging.Request) (logging.Batch, error) {
	var batch logging.Batch
	err := c.Call(ctx, "logging.entries", &batch, req)
	return batch, err
}
