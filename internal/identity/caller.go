// Package identity carries the authenticated caller across RPC and job boundaries.
package identity

import (
	"context"
	"strings"
)

// Caller is who made a call to the server (core-api.md, "Caller"): the app,
// the command line, a plugin, an agent or a web user.
type Caller string

const (
	App Caller = "app"
	CLI Caller = "cli"
)

const (
	pluginPrefix = "plugin:"
	webPrefix    = "web:"
	agentPrefix  = "agent:"
)

// Plugin is the caller for the plugin with the given ID.
func Plugin(id string) Caller { return Caller(pluginPrefix + id) }

// Agent is the caller for an agent's call to the MCP server, named by the
// client the agent connected with.
func Agent(client string) Caller { return Caller(agentPrefix + client) }

// PluginID returns the plugin's ID for a plugin caller, or "" for any other.
func (c Caller) PluginID() string {
	if id, ok := strings.CutPrefix(string(c), pluginPrefix); ok {
		return id
	}
	return ""
}

// WebUser returns the user's name for a web caller, or "" for any other.
func (c Caller) WebUser() string {
	if user, ok := strings.CutPrefix(string(c), webPrefix); ok {
		return user
	}
	return ""
}

// Web is the caller for the web user with the given name.
func Web(user string) Caller { return Caller(webPrefix + user) }

type callerKey struct{}

// WithCaller returns a copy of ctx for calls made by c. The connection a call
// arrives on decides its caller, so no caller can claim to be another.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// CallerFrom returns who made the call ctx belongs to, or "" for work no
// connection asked for, such as an agent's call straight to the MCP server.
func CallerFrom(ctx context.Context) Caller {
	c, _ := ctx.Value(callerKey{}).(Caller)
	return c
}
