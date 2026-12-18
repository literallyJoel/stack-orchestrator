// Package desktop runs the Wails client and connects it to a local or remote
// workspace server.
package desktop

import (
	"context"
	"io/fs"
	"log"
	"log/slog"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// Run serves the embedded frontend until the desktop app exits.
func Run(assets fs.FS, startInMenuBar bool) error {
	sysenv.Warm()
	appDir, err := server.DefaultAppDir()
	if err != nil {
		return err
	}

	mac := runtime.GOOS == "darwin"
	// Desktop notifications use the Notification Center on macOS and the
	// freedesktop notification service on Linux.
	notify := mac || runtime.GOOS == "linux"
	menuBarOnly := mac && startInMenuBar
	policy := application.ActivationPolicyRegular
	if menuBarOnly {
		policy = application.ActivationPolicyAccessory
	}

	var app *application.App
	var window *application.WebviewWindow
	var approvalOrigins sync.Map
	desktop := &desktopNotifications{service: notifications.New()}
	toUI := func(name string, data any) {
		if app != nil {
			app.Event.Emit(name, data)
		}
	}
	// The app's own questions and the desktop parts' wait in one queue, which
	// brings the window forward to ask them.
	prompts := desktopapi.NewPrompts(func(pending []desktopapi.Pending) {
		toUI(promptsEvent, pending)
		if len(pending) > 0 && window != nil {
			window.Show()
			window.Focus()
		}
	})
	conn := newConn(appDir)
	// The desktop parts' states and events go to the UI, as server plugins' do.
	plugins := newClientPlugins(appDir, toUI, prompts, desktopActions{notifications: desktop, notify: notify, server: conn})
	conn.plugins = plugins
	updates := newAppUpdates(toUI)
	proxies := serviceProxies(conn)
	chunks := newPluginChunks(appDir, conn, plugins)
	go func() {
		if err := chunks.clean(time.Now()); err != nil {
			log.Printf("Clean the plugin chunk cache: %v", err)
		}
	}()
	conn.onState = func(st ConnectionState) {
		if st.Status != "connected" {
			approvalOrigins.Clear()
		}
		toUI(connectionEvent, st)
	}
	conn.onEvent = func(session serverSession, name string, data any) {
		toUI(name, data)
		switch data := data.(type) {
		case server.JobDone:
			if notify {
				go desktop.send(data.Job, data.Title)
			}
			return
		case approvals.Request:
			if notify {
				service := &ApprovalService{session}
				approvalOrigins.Store(data.ID, service)
				go desktop.sendApproval(data, func() bool {
					pending, err := service.Pending()
					return err == nil && slices.ContainsFunc(pending, func(req approvals.Request) bool {
						return req.ID == data.ID
					})
				})
			}
			return
		case approvals.Closed:
			if notify {
				approvalOrigins.Delete(data.ID)
				go desktop.dismissApproval(data.ID)
			}
			return
		}
		if name == server.OpenURLEvent {
			if url, ok := data.(string); ok && app != nil {
				if err := app.Browser.OpenURL(url); err != nil {
					log.Printf("Open %s: %v", url, err)
				}
			}
			return
		}
		if title, body := agentDesktopMessage(name, data); notify && title != "" {
			go func() {
				if window != nil && (!window.IsVisible() || window.IsMinimised()) {
					desktop.deliver("", title, body)
				}
			}()
		}
	}
	desktop.service.OnNotificationResponse(func(result notifications.NotificationResult) {
		if plugin, id, action, ok := pluginNotificationAction(result); ok {
			plugins.api.Act(plugin, id, action)
			return
		}
		if id, approve, ok := notificationApproval(result); ok {
			origin, pending := approvalOrigins.LoadAndDelete(id)
			if !pending {
				return
			}
			if err := origin.(*ApprovalService).Decide(id, approve); err != nil {
				log.Printf("Respond to approval notification: %v", err)
			}
		}
	})

	services := append([]application.Service{
		application.NewService(desktop),
		application.NewService(&ConnectionService{c: conn, progress: func(p ServerUpdateProgress) { toUI(serverUpdateEvent, p) }}),
		application.NewService(&PromptService{prompts: prompts}),
		application.NewService(&ClientPluginService{p: plugins, c: conn}),
		application.NewService(updates),
	}, proxies...)

	app = application.New(application.Options{
		Name:        "Stack Orchestrator",
		Description: "Run a compose stack alongside branch worktrees",
		Services:    services,
		// Wails debug logging includes binding arguments, such as prompt answers.
		LogLevel:   slog.LevelInfo,
		OnShutdown: plugins.host.Stop,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: chunks.middleware,
		},
		Mac: application.MacOptions{
			ActivationPolicy: policy,
		},
		// The window's Wayland app_id comes from this id, and desktops use it to
		// find the .desktop file and its icon (StartupWMClass in build/linux).
		Linux: application.LinuxOptions{
			ApplicationID: "com.local.stack-orchestrator",
		},
	})

	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Stack Orchestrator",
		Width:            1200,
		Height:           800,
		BackgroundColour: application.NewRGB(250, 250, 250),
		URL:              "/",
		Hidden:           menuBarOnly,
	})
	if mac {
		addMenuBar(app, window, conn, plugins.api)
		if !menuBarOnly {
			app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(_ *application.ApplicationEvent) {
				window.Show()
			})
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	plugins.start(func() { conn.Start(ctx) })
	updates.checker.Start()
	defer updates.checker.Stop()

	return app.Run()
}
