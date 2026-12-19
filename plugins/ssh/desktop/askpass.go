package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/desktopapi"
)

const (
	askpassSocketEnv = "STACK_ORCHESTRATOR_ASKPASS_SOCKET"
	askpassDir       = "/tmp"
	askpassPrefix    = "so-ssh-"
	askpassName      = "askpass"
	// askpassTimeout is how long ssh waits for the user to answer.
	askpassTimeout   = 3 * time.Minute
	askpassHandshake = 5 * time.Second
)

type askpassQuestion struct {
	Text string
	Hint string
}

// caller is how the plugin reaches the app: its desktop API.
type caller interface {
	Call(ctx context.Context, method string, result any, args ...any) error
}

// startAskpass answers OpenSSH's askpass questions with the user's answers,
// asked through the app's prompts, until the returned func is called. The app
// runs ssh after Connect returns, so the socket outlives each connection.
// Answers are sent once to the local askpass process, without putting them
// into settings or the environment.
func startAskpass(ctx context.Context, app caller) (string, func(), error) {
	dir, err := os.MkdirTemp(askpassDir, askpassPrefix)
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, askpassName)
	listener, err := net.Listen("unix", path)
	if err != nil {
		_ = os.Remove(dir)
		return "", nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			serveAskpass(ctx, conn, app)
		}
	}()
	return path, func() {
		cancel()
		_ = listener.Close()
		<-done
		_ = os.Remove(dir)
	}, nil
}

func serveAskpass(ctx context.Context, conn net.Conn, app caller) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(askpassHandshake))
	var question askpassQuestion
	if err := json.NewDecoder(io.LimitReader(conn, 16<<10)).Decode(&question); err != nil || question.Hint == "none" {
		return
	}
	// The prompt is withdrawn when the askpass process goes away, as when the
	// app stopped ssh because it gave up connecting.
	_ = conn.SetReadDeadline(time.Time{})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		_, _ = io.Copy(io.Discard, conn)
		cancel()
	}()

	kind := desktopapi.Secret
	switch {
	case strings.Contains(question.Text, "Are you sure you want to continue connecting"):
		kind = desktopapi.HostKey
	case question.Hint == "confirm" || strings.Contains(question.Text, "Please type 'yes'"):
		kind = desktopapi.Confirm
	}
	var answer *string // null when the user cancels
	if err := app.Call(ctx, "prompt.ask", &answer, desktopapi.Prompt{Kind: kind, Title: "SSH authentication", Message: question.Text}); err == nil {
		_ = json.NewEncoder(conn).Encode(answer)
	}
}

// runAskpass is the plugin's program in OpenSSH's askpass mode. Its stdout goes
// to OpenSSH through a private pipe.
func runAskpass(socket string, args []string) int {
	dir := filepath.Dir(socket)
	if len(args) != 1 || filepath.Clean(socket) != socket || filepath.Base(socket) != askpassName ||
		filepath.Dir(dir) != askpassDir || !strings.HasPrefix(filepath.Base(dir), askpassPrefix) {
		return 1
	}
	conn, err := net.DialTimeout("unix", socket, askpassHandshake) // #nosec G704 -- Only the plugin's private, local Unix socket is accepted.
	if err != nil {
		return 1
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(askpassTimeout))
	// ssh started this process. When ssh is stopped nobody wants the answer,
	// so stop waiting for it and have the plugin withdraw the prompt.
	ssh := os.Getppid()
	go func() {
		for os.Getppid() == ssh {
			time.Sleep(time.Second)
		}
		_ = conn.Close()
	}()
	question := askpassQuestion{Text: args[0], Hint: os.Getenv("SSH_ASKPASS_PROMPT")}
	if err := json.NewEncoder(conn).Encode(question); err != nil {
		return 1
	}
	var answer *string
	if err := json.NewDecoder(io.LimitReader(conn, 8<<10)).Decode(&answer); err != nil {
		return 1
	}
	if answer == nil {
		// Cancelling the prompt cancels the connection. Failing the answer
		// instead would have ssh ask again, or try another way to sign in.
		_, _ = fmt.Fprintln(os.Stderr, "Connecting was cancelled")
		if process, err := os.FindProcess(ssh); err == nil {
			_ = process.Kill()
		}
		return 1
	}
	if _, err := fmt.Fprintln(os.Stdout, *answer); err != nil {
		return 1
	}
	return 0
}
