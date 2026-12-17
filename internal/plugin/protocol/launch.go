package protocol

import (
	"encoding/json"
	"path/filepath"
)

const (
	Version = "0.1.0"

	SocketEnv  = "STACK_ORCHESTRATOR_PLUGIN_SOCKET"
	DataDirEnv = "STACK_ORCHESTRATOR_PLUGIN_DATA"

	HandshakeMethod = "$/handshake"
	HealthMethod    = "$/health"
	StopMethod      = "$/stop"
)

// The handshake precedes the RPC stream and takes named parameters.
type Handshake struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  HandshakeParams `json:"params"`
}

type HandshakeParams struct {
	Token    string `json:"token"`
	ID       string `json:"id"`
	Version  string `json:"version"`
	Protocol string `json:"protocol"`
}

// DataDir survives updates and rollbacks. The SDK also derives the app's
// shared directory from this layout (docs/plugins/protocol.md).
func DataDir(appDir, id string) string { return filepath.Join(appDir, "plugin-data", id) }
func AppDir(dataDir string) string     { return filepath.Dir(filepath.Dir(dataDir)) }
