// Command stack-orchestrator-server runs the Stack Orchestrator server on the
// machine the stack runs on. It has no user interface and needs no desktop
// libraries, so it runs on a headless server; the Stack Orchestrator app
// connects to it on the same machine or over SSH.
package main

import (
	"os"

	"github.com/literallyJoel/stack-orchestrator/internal/server"
)

func main() {
	os.Exit(server.Main("stack-orchestrator-server", os.Args[1:]))
}
