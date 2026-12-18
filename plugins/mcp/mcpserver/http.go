package mcpserver

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type Request struct {
	Body       string `json:"body"`
	Session    string `json:"session"`
	EndSession bool   `json:"endSession,omitempty"`
	// Only a local GET handler can deliver notifications. Relayed calls
	// cross the RPC boundary without this transport capability.
	notifications bool
}

type Response struct {
	Status  int    `json:"status"`
	Body    string `json:"body"`
	Session string `json:"session"`
}

func URL(port int) string { return fmt.Sprintf("http://127.0.0.1:%d/mcp", port) }

// Endpoint is the HTTP server Listen started.
type Endpoint struct {
	http *http.Server
	ln   net.Listener
}

// Close stops the server and frees its port before it returns, so the port
// can be listened on again at once. http.Server.Close alone leaves the port
// taken until Serve, in its goroutine, has started.
func (s *Endpoint) Close() error {
	err := s.http.Close()
	_ = s.ln.Close() // already closed once Serve has started
	return err
}

func Listen(port int, handler http.Handler, stopped func(error)) (*Endpoint, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, fmt.Errorf("listen for agents on port %d: %w", port, err)
	}
	srv := &Endpoint{http: &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}, ln: ln}
	go func() {
		if err := srv.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = srv.Close()
			stopped(err)
		}
	}()
	return srv, nil
}

// HTTPHandler serves MCP over streamable HTTP for agents with the token:
// requests to POST /mcp go to dispatch, and GET /mcp to stream, which keeps a
// stream of notifications open. With a nil stream, GET is not served.
func HTTPHandler(token string, dispatch func(context.Context, Request) (Response, error), stream http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" || subtle.ConstantTimeCompare([]byte(bearer), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a valid Stack Orchestrator token is required"})
			return
		}
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet && stream != nil {
			stream(w, r)
			return
		}
		input := Request{Session: r.Header.Get("Mcp-Session-Id"), notifications: stream != nil}
		switch r.Method {
		case http.MethodPost:
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
			if err != nil {
				http.Error(w, "could not read the request", http.StatusBadRequest)
				return
			}
			input.Body = string(body)
		case http.MethodDelete:
			input.EndSession = true
		default:
			allow := "POST, DELETE"
			if stream != nil {
				allow += ", GET"
			}
			w.Header().Set("Allow", allow)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		reply, err := dispatch(r.Context(), input)
		if err != nil {
			var req rpcRequest
			_ = json.Unmarshal([]byte(input.Body), &req)
			writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32000, Message: "Stack Orchestrator could not reach its server: " + err.Error()}})
			return
		}
		if reply.Session != "" {
			w.Header().Set("Mcp-Session-Id", reply.Session)
		}
		if reply.Body != "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(reply.Status)
		_, _ = io.WriteString(w, reply.Body)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
