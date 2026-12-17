package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/mcpserver"
)

// toolList holds the tools on offer: the core's, and those the running
// plugins declare, so a plugin's tools come and go with its state.
type toolList struct {
	mu    sync.RWMutex
	tools []mcpserver.Tool
}

func (l *toolList) get() []mcpserver.Tool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.tools)
}

func (l *toolList) replace(tools []mcpserver.Tool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if reflect.DeepEqual(l.tools, tools) {
		return false
	}
	l.tools = tools
	return true
}

// refreshTools reads the tools from the core again, and tells the agents
// when they changed. On failure the list stays as it was.
func (s *Service) refreshTools(ctx context.Context) error {
	var core, plugins []mcpserver.Tool
	if err := s.p.Core.Call(ctx, "tools.list", &core); err != nil {
		return err
	}
	if err := s.p.Core.Call(ctx, "tools.plugins", &plugins); err != nil {
		return err
	}
	if s.tools.replace(append(core, plugins...)) {
		s.agents.ToolsChanged()
		s.actionsChanged()
	}
	return nil
}

func (s *Service) watchCore() {
	s.p.OnBroadcast("plugin.state", func(json.RawMessage) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.refreshTools(ctx); err != nil {
			slog.Warn("The tool list could not be refreshed", "err", err)
		}
	})
	s.p.OnBroadcast("mcp:audit", func(entry json.RawMessage) {
		if err := s.p.Emit("audit", entry); err != nil {
			slog.Warn("An activity log entry could not be sent", "err", err)
		}
	})
}
