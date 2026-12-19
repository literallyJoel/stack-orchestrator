package desktop

import (
	"context"
	"fmt"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/pkg/agentcli"
	"github.com/literallyJoel/stack-orchestrator/pkg/review"
)

func addMenuBar(app *application.App, window *application.WebviewWindow, conn *Conn, plugins *desktopapi.API) {
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		event.Cancel()
		window.Hide()
	})

	tray := app.SystemTray.New()
	tray.SetLabel("Stacks")
	tray.SetTooltip("Stack Orchestrator")
	menu := app.NewMenu()
	showMenu := func() {
		// The previous popup is closed. Release its handlers and rebuild the
		// existing native menu from the latest jobs and approval requests.
		menu.Destroy()
		populateMenu(app, conn, menu, window)
		addPluginItems(menu, plugins)
		addWindowItems(app, window, menu)
		tray.SetMenu(menu)
		tray.OpenMenu()
	}
	tray.OnClick(showMenu).OnRightClick(showMenu)
}

// populateMenu adds the connected server's items.
func populateMenu(app *application.App, connection *Conn, menu *application.Menu, window *application.WebviewWindow) {
	conn := connection.State()
	if conn.Status != "connected" {
		label := "Connecting to " + conn.Label + "…"
		if conn.Status == "disconnected" {
			label = "Not connected to " + conn.Label
		}
		menu.Add(label).SetEnabled(false)
		menu.Add("Retry").OnClick(func(_ *application.Context) { connection.wake() })
		return
	}
	if conn.Update.blocks() {
		message := "The server on " + conn.Label + " needs an update"
		if conn.Update.UpdateApp {
			message = "Stack Orchestrator needs an update"
		}
		menu.Add(message).SetEnabled(false)
		return
	}
	session, err := connection.current(context.Background())
	if err != nil {
		menu.Add(err.Error()).SetEnabled(false)
		return
	}
	approvalService := &ApprovalService{session}
	if !session.state.Target.isThisComputer() {
		menu.Add("Server: " + session.state.Label).SetEnabled(false)
	}
	status, hasStack := "No stack selected", false
	settings, err := (&SettingsService{session}).Get()
	if err == nil {
		for _, stack := range settings.Stacks {
			if stack.ID == settings.ActiveStackID {
				status, hasStack = "Stack: "+stack.Name, true
			}
		}
	}
	menu.Add(status).SetEnabled(false)
	if hasStack {
		addRunMenu(app, menu, &OverlayService{session}, settings)
	}
	var mcp struct {
		Running bool `json:"running"`
	}
	mcpAvailable := callServer(session, "mcp.Status", &mcp) == nil
	if mcpAvailable {
		label := "MCP server stopped"
		if mcp.Running {
			label = "MCP server running"
		}
		menu.Add(label).SetEnabled(false)
	}

	if pending, _ := approvalService.Pending(); len(pending) > 0 {
		submenu := menu.AddSubmenu(fmt.Sprintf("Agent approvals (%d)", len(pending)))
		slices.SortFunc(pending, func(a, b approvals.Request) int { return a.Asked.Compare(b.Asked) })
		for _, request := range pending {
			label := request.Tool
			if request.Client != "" {
				label += " · " + request.Client
			}
			submenu.Add(review.Abbreviate(label)).OnClick(func(_ *application.Context) {
				if needsWindow(request) {
					window.Show()
					window.Focus()
					return
				}
				askAgentApproval(app, approvalService, request)
			})
		}
	}
	if recent, _ := (&JobService{session}).List(); len(recent) > 0 {
		jobsMenu := menu.AddSubmenu("Recent jobs")
		for _, job := range recent[:min(5, len(recent))] {
			jobsMenu.Add(fmt.Sprintf("%s · %s", job.Title, job.Status)).SetEnabled(false)
		}
	}

	if !mcpAvailable {
		return
	}
	menu.AddSeparator()
	connect := menu.AddSubmenu("Connect MCP agent")
	for _, agent := range agentcli.Agents {
		connect.Add(agent.Name).OnClick(func(_ *application.Context) {
			go func() {
				if err := callServer(session, "mcp.Connect", nil, agent.ID); err != nil {
					app.Dialog.Error().SetTitle("Could not connect " + agent.Name).SetMessage(err.Error()).Show()
					return
				}
				app.Dialog.Info().SetTitle(agent.Name + " connected").SetMessage("New sessions can use the Stack Orchestrator MCP tools.").Show()
			}()
		})
	}
}

// addPluginItems adds each desktop part's items under its name. Clicking one
// tells only that plugin.
func addPluginItems(menu *application.Menu, plugins *desktopapi.API) {
	for _, m := range plugins.Menus() {
		menu.AddSeparator()
		menu.AddSectionHeader(m.Name)
		for _, item := range m.Items {
			entry := menu.Add(item.Label)
			if item.ID == "" {
				entry.SetEnabled(false)
				continue
			}
			entry.OnClick(func(*application.Context) { plugins.Click(m.Plugin, item.ID) })
		}
	}
}

// recentRuns is how many overlays the menu offers, most recently run first.
const recentRuns = 8

func runLabel(overlayID string) string {
	if overlayID == "" {
		return "Main checkouts"
	}
	return overlayID
}

// addRunMenu switches what the active stack runs from. The job's notification
// reports the result.
func addRunMenu(app *application.App, menu *application.Menu, overlays *OverlayService, settings server.SettingsView) {
	active := settings.ActiveOverlayID
	run := menu.AddSubmenu("Running from: " + runLabel(active))
	use := func(id string) func(*application.Context) {
		return func(*application.Context) {
			go func() {
				if _, err := overlays.Use(id); err != nil {
					app.Dialog.Error().SetTitle("Could not switch to " + runLabel(id)).SetMessage(err.Error()).Show()
				}
			}()
		}
	}
	if previous := settings.PreviousOverlayID; previous != nil {
		run.Add("Back to " + runLabel(*previous)).OnClick(use(*previous))
		run.AddSeparator()
	}
	run.AddCheckbox(runLabel(""), active == "").SetEnabled(active != "").OnClick(use(""))
	if len(settings.Overlays) > 0 {
		run.AddSectionHeader("Overlays")
	}
	for _, o := range settings.Overlays[:min(recentRuns, len(settings.Overlays))] {
		run.AddCheckbox(o.ID, o.ID == active).SetEnabled(o.ID != active).OnClick(use(o.ID))
	}
}

func addWindowItems(app *application.App, window *application.WebviewWindow, menu *application.Menu) {
	menu.AddSeparator()
	menu.Add("Open Stack Orchestrator").OnClick(func(_ *application.Context) {
		window.Show()
		window.Focus()
	})
	// Quitting the app leaves the server, its jobs and its MCP server running.
	menu.Add("Quit Stack Orchestrator").OnClick(func(_ *application.Context) { app.Quit() })
}

func askAgentApproval(app *application.App, service *ApprovalService, req approvals.Request) {
	decide := func(approve bool) {
		if err := service.Decide(req.ID, approve); err != nil {
			app.Dialog.Error().SetTitle("Could not answer the request").SetMessage(err.Error()).Show()
		}
	}
	message := req.Summary
	if req.Client != "" {
		message = "Requested by " + req.Client + "\n\n" + message
	}
	dialog := app.Dialog.Question().SetTitle("Allow " + req.Tool + "?").SetMessage(message)
	dialog.AddButton("Deny").SetAsDefault().SetAsCancel().OnClick(func() { decide(false) })
	dialog.AddButton("Approve").OnClick(func() { decide(true) })
	dialog.Show()
}
