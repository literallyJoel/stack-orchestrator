// Package mcpserver is a small MCP server over streamable HTTP. It checks a bearer
// token, lists the tools on offer, asks the user before a tool that should ask,
// and hands each call to the core to run.
package mcpserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/review"
	plugin "github.com/literallyJoel/stack-orchestrator/plugins/mcp"
)

const ProtocolVersion = "2025-06-18"

// The badges of a tool, which say what it may do (manifest.md, "MCP tools").
const (
	// Read tools change nothing and never ask.
	Read = "read"
	// Reversible tools change state the user can undo or that is cheap to repeat.
	Reversible = "reversible"
	// Interrupting tools can disrupt the user's work, such as switching the
	// active overlay, restarting services, or touching their checkout.
	Interrupting = "interrupting"
)

// Tool is a tool on offer to agents, as the core API lists it (core-api.md,
// "Tools").
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Badge       string         `json:"badge"`
	Schema      map[string]any `json:"input"`
	// AskFirst is the default for the tool's "Ask first" switch.
	AskFirst bool `json:"askFirst"`
}

type Server struct {
	// Tools lists the tools on offer now, so a tool can come and go while the
	// server runs.
	Tools func() []Tool
	// Approve asks the user to allow the client's call of a tool, whose
	// arguments are summarised, and returns whether they did.
	Approve func(ctx context.Context, client string, t Tool, summary string) bool
	// Call runs a tool as the agent the client names and returns its result.
	Call func(ctx context.Context, client, tool string, args map[string]any) (json.RawMessage, error)
	// Confirm says whether a non-read tool asks the user first. When nil, the
	// tool's default decides.
	Confirm func(Tool) bool

	mu       sync.Mutex
	sessions map[string]*session
	// streams are the agents' open notification streams, each told when the
	// tool list changes.
	streams map[chan struct{}]bool
}

// toolsChanged is MCP's notification that the tool list changed.
const toolsChanged = `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`

// ToolsChanged tells each agent with a notification stream open that the
// tool list changed, so it lists the tools again.
func (s *Server) ToolsChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for changed := range s.streams {
		select {
		case changed <- struct{}{}:
		default: // already told, and not yet sent
		}
	}
}

// Stream serves an agent's GET request: a stream of server-sent events, on
// which it is told each time the tool list changes, until it disconnects.
func (s *Server) Stream(w http.ResponseWriter, r *http.Request) {
	client, ok := s.session(r.Header.Get("Mcp-Session-Id"), false)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	changed := make(chan struct{}, 1)
	s.mu.Lock()
	if s.streams == nil {
		s.streams = map[chan struct{}]bool{}
	}
	s.streams[changed] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.streams, changed)
		s.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flush := http.NewResponseController(w).Flush
	if flush() != nil {
		return
	}
	for {
		select {
		case <-changed:
			if _, err := io.WriteString(w, "data: "+toolsChanged+"\n\n"); err != nil || flush() != nil {
				return
			}
		case <-r.Context().Done():
			return
		case <-client.done:
			return
		}
	}
}

type rpcRequest struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method"`
	Params  json.RawMessage  `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Result  any              `json:"result,omitempty"`
	Error   *rpcError        `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) Dispatch(ctx context.Context, input Request) (Response, error) {
	client, ok := s.session(input.Session, input.EndSession)
	if !ok {
		// A relay can reconnect to a different server. A 404 tells the MCP
		// client to initialize again before it can run tools there.
		return Response{Status: http.StatusNotFound}, nil
	}
	if input.EndSession {
		return Response{Status: http.StatusNoContent}, nil
	}
	var req rpcRequest
	if err := json.Unmarshal([]byte(input.Body), &req); err != nil {
		return encodeResponse(http.StatusBadRequest, "", rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
	}
	if req.ID == nil {
		return Response{Status: http.StatusAccepted}, nil
	}
	var session string
	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &p)
		session = s.newSession(p.ClientInfo.Name)
		version := p.ProtocolVersion
		if version == "" {
			version = ProtocolVersion
		}
		resp.Result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": input.notifications}},
			"serverInfo":      map[string]any{"name": "stack-orchestrator", "version": plugin.Manifest.Version()},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": s.toolList()}
	case "tools/call":
		resp.Result = s.call(ctx, client.name, req.Params)
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return encodeResponse(http.StatusOK, session, resp)
}

func (s *Server) toolList() []map[string]any {
	tools := s.Tools()
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		out = append(out, map[string]any{
			"name":        t.Name,
			"description": t.Description + " [" + t.Badge + "]",
			"inputSchema": t.Schema,
		})
	}
	return out
}

// call runs one tool and returns an MCP tool result. Failures come back as
// results marked as errors, so the agent can read them and carry on.
func (s *Server) call(ctx context.Context, client string, raw json.RawMessage) map[string]any {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return toolError("bad tool call: " + err.Error())
	}
	var t Tool
	for _, tool := range s.Tools() {
		if tool.Name == p.Name {
			t = tool
			break
		}
	}
	if t.Name == "" {
		return toolError("there is no tool called " + p.Name)
	}
	if t.Badge != Read && s.asks(t) && !s.Approve(ctx, client, t, review.ReviewDetails(p.Arguments)) {
		return toolError(fmt.Sprintf("%s was not approved. Ask the user in the thread before trying again.", t.Name))
	}
	result, err := s.Call(ctx, client, t.Name, p.Arguments)
	if err != nil {
		return toolError(err.Error())
	}
	response, err := toolResult(result)
	if err != nil {
		return toolError(err.Error())
	}
	return response
}

func (s *Server) asks(t Tool) bool {
	if s.Confirm != nil {
		return s.Confirm(t)
	}
	return t.AskFirst
}

// toolResult sends a result as text. It is also sent as structured content when
// it is an object, because MCP clients reject structured content that is a list
// or a plain value.
func toolResult(result json.RawMessage) (map[string]any, error) {
	var text bytes.Buffer
	if err := json.Indent(&text, result, "", "  "); err != nil {
		return nil, fmt.Errorf("read tool result: %w", err)
	}
	out := map[string]any{"content": []map[string]any{{"type": "text", "text": text.String()}}}
	if text.Bytes()[0] == '{' {
		out["structuredContent"] = json.RawMessage(text.Bytes())
	}
	return out, nil
}

func toolError(msg string) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": msg}}, "isError": true}
}

type session struct {
	name     string
	done     chan struct{}
	lastUsed time.Time
}

// Some agents exit without sending DELETE. Keep the most recently used
// sessions and let older clients initialize again on their next request.
const maxSessions = 256

func (s *Server) newSession(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions == nil {
		s.sessions = make(map[string]*session)
	}
	if len(s.sessions) >= maxSessions {
		var oldest string
		for id, client := range s.sessions {
			if oldest == "" || client.lastUsed.Before(s.sessions[oldest].lastUsed) {
				oldest = id
			}
		}
		s.endSession(oldest)
	}
	if name == "" {
		name = "agent"
	}
	id := review.NewID()
	s.sessions[id] = &session{name: name, done: make(chan struct{}), lastUsed: time.Now()}
	return id
}

func (s *Server) session(id string, end bool) (*session, bool) {
	if id == "" {
		return &session{name: "agent"}, !end
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	client, ok := s.sessions[id]
	if !ok {
		return nil, false
	}
	if end {
		s.endSession(id)
	} else {
		client.lastUsed = time.Now()
	}
	return client, true
}

func (s *Server) endSession(id string) {
	close(s.sessions[id].done)
	delete(s.sessions, id)
}

func NewToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func encodeResponse(status int, session string, v rpcResponse) (Response, error) {
	data, err := json.Marshal(v)
	return Response{Status: status, Body: string(data) + "\n", Session: session}, err
}
