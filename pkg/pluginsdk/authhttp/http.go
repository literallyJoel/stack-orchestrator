// Package authhttp connects an authenticating proxy to a plugin over a private Unix socket.
// The server's private directory is the trust boundary between its processes.
// Never forward these requests to the TCP listener, which can grant owner access.
package authhttp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
)

const userHeader = "X-Stack-Orchestrator-User"

func socket(dir string) (string, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("expected a private plugin data directory at %s", dir)
	}
	return filepath.Join(dir, "http.sock"), nil
}

func Listen(dataDir string) (net.Listener, error) {
	path, err := socket(dataDir)
	if err != nil {
		return nil, err
	}
	// The host runs one process per plugin. A crash can leave the socket behind.
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

// User is only for requests received on Listen's private socket.
func User(r *http.Request) string {
	if values := r.Header.Values(userHeader); len(values) == 1 {
		return strings.TrimSpace(values[0])
	}
	return ""
}

// Proxy replaces the supplied username with the verified login. An empty
// login lets the application serve its own access-denied page.
func Proxy(ctx context.Context, dataDir string, identify func(*http.Request) string) (http.Handler, error) {
	path, err := socket(dataDir)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	// A contributor can run with only local access. Do not advertise a
	// working proxy until the service's private listener accepts connections.
	probe, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	_ = probe.Close()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", path)
	}}
	context.AfterFunc(ctx, transport.CloseIdleConnections)
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			// Keep the original Host for WebSocket origin checks. Rewrite runs
			// after removal of headers named in Connection.
			r.Out.URL.Scheme, r.Out.URL.Host = "http", "plugin"
			r.Out.Header.Set(userHeader, identify(r.In))
		},
	}, nil
}

// ServiceDir is the data directory of the plugin contributing the service.
func ServiceDir(appDir, id string) string { return protocol.DataDir(appDir, id) }
