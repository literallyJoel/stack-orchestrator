// Package rpc connects the app to its server. Both ends exchange JSON-RPC 2.0
// messages, one JSON object per line, over a single stream: a Unix socket on
// the same machine, or an SSH session's stdin and stdout for a remote server.
// Calls and the server's events share the stream, so a client knows it has
// lost the server as soon as the stream ends.
//
// The server speaks first, with a hello that names the protocol version and
// describes the server. A client skips anything before the hello, such as what
// a remote login shell prints on startup.
//
// A Peer speaks the plugin protocol (docs/plugins/protocol.md) instead: both
// sides serve methods and call each other's on the one stream, with no hello.
package rpc

import (
	"encoding/json"
	"fmt"
)

// Protocol is the version of the messages and of the services' methods. A
// client refuses a server with a different version.
const Protocol = 1

const (
	helloMethod  = "hello"
	eventMethod  = "event"
	cancelMethod = "$/cancelRequest"
	readyMethod  = "$/ready"
	callerMethod = "$/caller"
)

// Hello describes the server a client has connected to.
type Hello struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version"`
	// Contract fingerprints the server's methods and events, so a client can
	// tell a server from another build that it cannot work with.
	Contract string `json:"contract,omitempty"`
	Host     string `json:"host"`
	PID      int    `json:"pid"`
	// Executable and ExecutableModTime identify the binary the server runs,
	// so a client that started it can tell when it has since been replaced.
	Executable        string `json:"executable"`
	ExecutableModTime int64  `json:"executableModTime"`
	AppDir            string `json:"appDir"`
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *uint64         `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

type cancelRequest struct {
	ID uint64 `json:"id"`
}

// callerParams names the caller a client calls for (Client.SetCaller).
type callerParams struct {
	Caller string `json:"caller"`
}

type event struct {
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

// Error is a failed call. Message is the error the service returned, which the
// client passes on unchanged. Data adds details for the codes that define them.
type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// Is matches an *Error with the same code, so an error can be told by its
// code with errors.Is and a sentinel, wherever it came from.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	codeInternal       = -32603
	// codeService is an error the service method returned.
	codeService = 1

	// The plugin protocol's own codes (docs/plugins/protocol.md).
	CodeNotRunning   = 2 // Data: {"plugin": "<id>", "state": "<state>"}
	CodeNotAllowed   = 3
	CodeIncompatible = 4
	CodeUnavailable  = 5 // Data: {"plugin": "<id>"}
)

func newEvent(name string, data any) (message, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return message{}, err
	}
	params, _ := json.Marshal(event{Name: name, Data: raw})
	return message{JSONRPC: "2.0", Method: eventMethod, Params: params}, nil
}

func errorf(code int, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}
