// Command desktop is the ssh plugin's desktop part: the transport that reaches
// a server on another computer with the system's OpenSSH. Build it with
// `go build -o bin/ssh-desktop ./desktop`.
//
// The same program is ssh's askpass: the app runs ssh with it as SSH_ASKPASS,
// and it hands ssh's questions to the running desktop part, which asks the
// user through the app's prompts.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
	"github.com/literallyJoel/stack-orchestrator/plugins"
)

func main() {
	if socket := os.Getenv(askpassSocketEnv); socket != "" {
		os.Exit(runAskpass(socket, os.Args[1:]))
	}
	sysenv.Warm()
	os.Exit(run())
}

func run() int {
	p := plugins.SSH.New()
	socket, stopAskpass, err := startAskpass(context.Background(), p.Core)
	if err != nil {
		slog.Error("The SSH prompts could not be opened", "err", err)
		return 1
	}
	defer stopAskpass()
	t := sshTransport{askpass: socket, app: p.Core, progress: func(line string) {
		if err := p.Emit("installProgress", line); err != nil {
			slog.Warn("Could not report SSH installation progress", "err", err)
		}
	}}
	p.Handle("core.transport.Connect", t.Connect)
	p.Handle("core.transport.Run", t.Run)
	p.Handle("core.transport.TerminalCommand", t.TerminalCommand)
	p.Handle("core.transport.EditorAddress", t.EditorAddress)
	p.Handle("core.transport.IsLocal", t.IsLocal)
	p.Handle("ssh.InstallServer", t.InstallServer)
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		return 1
	}
	return 0
}
