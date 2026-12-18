// Command stack-orchestrator launches the desktop app or runs the workspace
// server when invoked with "serve" or "server <command>".
package main

//go:generate go run ./internal/genproxy
//go:generate go run ./internal/genweb

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/desktop"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if len(os.Args) > 1 {
		name := filepath.Base(os.Args[0])
		switch os.Args[1] {
		case "serve":
			os.Exit(server.Main(name, os.Args[1:]))
		case "server":
			os.Exit(server.Main(name+" server", os.Args[2:]))
		}
	}

	if err := desktop.Run(assets, slices.Contains(os.Args[1:], "--menu-bar")); err != nil {
		log.Fatal(err)
	}
}
