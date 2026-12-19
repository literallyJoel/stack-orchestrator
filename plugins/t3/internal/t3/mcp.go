// Package t3 connects the orchestrator to a T3 Code environment over its MCP
// endpoint: sign-in, reading projects and models, and starting threads.
package t3

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"

	plugin "github.com/literallyJoel/stack-orchestrator/plugins/t3"
)

const protocolVersion = "2025-06-18"

// ErrSignInNeeded means the stored sign-in is missing, expired or revoked.
var ErrSignInNeeded = errors.New("sign in to T3 Code first")

// refusedCall identifies requests that could not have started the requested work.
type refusedCall struct{ error }

func (e refusedCall) Unwrap() error { return e.error }

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Client is a minimal MCP client over streamable HTTP. It initialises a
// session on first use and sends each request as one POST.
type Client struct {
	baseURL   string
	token     string
	readOnly  bool
	http      *http.Client
	session   string
	ready     bool
	requestID int
	// secrets is where thread runs re-read the sign-in. Only a client made by
	// Credentials.Client has it.
	secrets Secrets
}

func newMCPClient(baseURL, token string) *Client {
	return &Client{
		baseURL: baseURL,
		token:   token,
		http:    &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *Client) initialise(ctx context.Context) error {
	if c.ready {
		return nil
	}
	var res struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "stack-orchestrator", "version": plugin.Manifest.Version()},
	}, &res); err != nil {
		return err
	}
	if err := c.notify(ctx, "notifications/initialized"); err != nil {
		return err
	}
	c.ready = true
	return nil
}

func (c *Client) callTool(ctx context.Context, name string, args any, out any) error {
	if err := c.initialise(ctx); err != nil {
		return refusedCall{err}
	}
	var res struct {
		Content           []struct{ Type, Text string } `json:"content"`
		StructuredContent json.RawMessage               `json:"structuredContent"`
		IsError           bool                          `json:"isError"`
	}
	if err := c.request(ctx, "tools/call", map[string]any{"name": name, "arguments": args}, &res); err != nil {
		return err
	}
	if res.IsError {
		return refusedCall{fmt.Errorf("T3 %s: %s", name, firstText(res.Content))}
	}
	raw := []byte(res.StructuredContent)
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte(firstText(res.Content))
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode %s result: %w", name, err)
	}
	return nil
}

func firstText(content []struct{ Type, Text string }) string {
	for _, c := range content {
		if c.Type == "text" {
			return c.Text
		}
	}
	return ""
}

func (c *Client) request(ctx context.Context, method string, params any, out any) error {
	c.requestID++
	id := c.requestID
	body, err := c.post(ctx, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}, id)
	if err != nil {
		return err
	}
	if body == nil {
		return fmt.Errorf("T3 %s: empty response", method)
	}
	var env struct {
		ID     *int            `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("T3 %s: bad response: %w", method, err)
	}
	if env.ID == nil || *env.ID != id {
		return fmt.Errorf("T3 %s: response ID does not match the request", method)
	}
	if env.Error != nil {
		return refusedCall{fmt.Errorf("T3 %s: %s", method, env.Error.Message)}
	}
	if out != nil && len(env.Result) > 0 {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

func (c *Client) notify(ctx context.Context, method string) error {
	_, err := c.post(ctx, map[string]any{"jsonrpc": "2.0", "method": method}, 0)
	return err
}

// post sends one message and returns the body of the response with the given
// id. It accepts a plain JSON reply or an event stream.
func (c *Client) post(ctx context.Context, msg map[string]any, id int) ([]byte, error) {
	payload, err := json.Marshal(msg)
	if err != nil {
		return nil, refusedCall{err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, resourceURL(c.baseURL), bytes.NewReader(payload))
	if err != nil {
		return nil, refusedCall{err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", protocolVersion)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	var dispatched atomic.Bool
	trace := &httptrace.ClientTrace{WroteHeaders: func() { dispatched.Store(true) }}
	resp, err := c.http.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		err = fmt.Errorf("reach T3 Code: %w", err)
		if !dispatched.Load() {
			return nil, refusedCall{err}
		}
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
		c.session = s
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, refusedCall{ErrSignInNeeded}
	}
	if resp.StatusCode == http.StatusAccepted || (id == 0 && resp.StatusCode >= 200 && resp.StatusCode < 300) {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		err := fmt.Errorf("T3 Code returned %s: %s", resp.Status, strings.TrimSpace(string(b)))
		switch resp.StatusCode {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotAcceptable,
			http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity, http.StatusTooManyRequests:
			return nil, refusedCall{err}
		}
		return nil, err
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return readSSE(resp.Body, id)
	}
	return io.ReadAll(resp.Body)
}

func readSSE(r io.Reader, id int) ([]byte, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	var data []string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if len(data) > 0 {
				msg := []byte(strings.Join(data, "\n"))
				data = nil
				var probe struct {
					ID *int `json:"id"`
				}
				if json.Unmarshal(msg, &probe) == nil && probe.ID != nil && *probe.ID == id {
					return msg, nil
				}
			}
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("T3 Code closed the stream without a reply")
}
