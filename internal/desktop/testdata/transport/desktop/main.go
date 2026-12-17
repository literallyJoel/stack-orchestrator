// Command desktop is a transport plugin for the app's tests. It connects with
// the dial command its saved server's settings name, and answers the other
// transport calls with what it was given.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

type settings struct {
	Dial []string          `json:"dial"`
	Env  map[string]string `json:"env"`
}

type connection struct {
	Command []string          `json:"command"`
	Env     map[string]string `json:"env"`
}

type runResult struct {
	ExitCode int    `json:"exitCode"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}

func main() {
	p := pluginsdk.New("faketransport", "0.1.0")
	p.Handle("core.transport.Connect", func(s settings, interactive bool) (connection, error) {
		return connection{Command: s.Dial, Env: s.Env}, nil
	})
	p.Handle("core.transport.Run", func(_ settings, command string, stdin []byte) (runResult, error) {
		return runResult{ExitCode: 3, Stdout: command, Stderr: string(stdin)}, nil
	})
	p.Handle("core.transport.TerminalCommand", func(_ settings, command string) ([]string, error) {
		return []string{"echo", command}, nil
	})
	p.Handle("core.transport.EditorAddress", func(_ settings, editor string) (*string, error) {
		if editor != "zed" {
			return nil, nil
		}
		address := "fake://vps"
		return &address, nil
	})
	p.Handle("core.transport.IsLocal", func(settings) (bool, error) { return false, nil })
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
