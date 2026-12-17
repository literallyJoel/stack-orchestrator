// Package desktop runs the Wails client and connects it to a local or remote
// workspace server.
package desktop

import (
	"context"
	"io/fs"
	"log"
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// Run serves the embedded frontend until the desktop app exits.
func Run(assets fs.FS) error {
	sysenv.Warm()
	appDir, err := server.DefaultAppDir()
	if err != nil {
		return err
	}

	var app *application.App
	conn := newConn(appDir)
	proxies := serviceProxies(conn)
	toUI := func(name string, data any) {
		if app != nil {
			app.Event.Emit(name, data)
		}
	}
	conn.onState = func(st ConnectionState) { toUI(connectionEvent, st) }
	conn.onEvent = func(session serverSession, name string, data any) {
		toUI(name, data)
		if name == server.OpenURLEvent {
			if url, ok := data.(string); ok && app != nil {
				if err := app.Browser.OpenURL(url); err != nil {
					log.Printf("Open %s: %v", url, err)
				}
			}
		}
	}

	services := append([]application.Service{
		application.NewService(&ConnectionService{c: conn}),
	}, proxies...)

	app = application.New(application.Options{
		Name:        "Stack Orchestrator",
		Description: "Run a compose stack alongside branch worktrees",
		Services:    services,
		LogLevel:    slog.LevelInfo,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Stack Orchestrator",
		Width:            1200,
		Height:           800,
		BackgroundColour: application.NewRGB(250, 250, 250),
		URL:              "/",
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn.Start(ctx)

	return app.Run()
}
