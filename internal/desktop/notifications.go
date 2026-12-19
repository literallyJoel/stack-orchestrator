package desktop

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/pkg/review"
)

const (
	approvalNotificationCategory = "stack-orchestrator-approval"
	approvalNotificationPrefix   = "approval-"
	approveNotificationAction    = "approve-request"
	denyNotificationAction       = "deny-request"
	// A desktop part's notification is "plugin.<plugin id>.<its own id>".
	pluginNotificationPrefix = "plugin."
)

type desktopNotifications struct {
	service         *notifications.NotificationService
	ready           atomic.Bool
	prompt          sync.Once
	approvalActions bool
}

func (d *desktopNotifications) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	if err := d.service.ServiceStartup(ctx, options); err != nil {
		log.Printf("Desktop notifications unavailable: %v", err)
		return nil
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		err := d.service.RegisterNotificationCategory(notifications.NotificationCategory{
			ID: approvalNotificationCategory,
			Actions: []notifications.NotificationAction{
				{ID: denyNotificationAction, Title: "Deny"},
				{ID: approveNotificationAction, Title: "Approve"},
			},
		})
		d.approvalActions = err == nil
		if err != nil {
			log.Printf("Register approval notification actions: %v", err)
		}
	}
	d.ready.Store(true)
	return nil
}

func (d *desktopNotifications) ServiceShutdown() error {
	if d.ready.Swap(false) {
		return d.service.ServiceShutdown()
	}
	return nil
}

func (d *desktopNotifications) send(info jobs.Info, title string) {
	body := info.Title
	switch info.Status {
	case jobs.Failed:
		title = "Operation failed"
		body += ". See Jobs for details."
	case jobs.Cancelled:
		title = "Operation cancelled"
	}
	d.deliver(fmt.Sprintf("%s-%d", info.ID, info.StartedAt.UnixNano()), title, body)
}

func (d *desktopNotifications) deliver(id, title, body string) {
	if id == "" {
		id = fmt.Sprintf("agent-%d", time.Now().UnixNano())
	}
	d.post(notifications.NotificationOptions{ID: id, Title: title, Body: body}, nil)
}

func (d *desktopNotifications) sendApproval(request approvals.Request, isPending func() bool) {
	client := request.Client
	if client == "" {
		client = "An agent"
	}
	body := client + " wants to run " + request.Tool + "."
	if request.Summary != "" {
		body += "\n" + request.Summary
	}
	options := notifications.NotificationOptions{
		ID: approvalNotificationPrefix + request.ID, Title: "Agent approval requested",
		Body: body, CategoryID: approvalNotificationCategory,
	}
	// A notification can crop a batch of targets above the Approve action.
	if needsWindow(request) {
		options.Body = "Review the full request in Stack Orchestrator."
		options.CategoryID = ""
	}
	d.post(options, isPending)
}

func needsWindow(request approvals.Request) bool {
	text := request.Client + request.Tool + request.Summary
	return strings.ContainsAny(text, "\r\n") || review.Abbreviate(text) != text
}

func (d *desktopNotifications) post(options notifications.NotificationOptions, isPending func() bool) {
	if !d.ready.Load() {
		return
	}
	d.prompt.Do(func() {
		if _, err := d.service.RequestNotificationAuthorization(); err != nil {
			log.Printf("Desktop notification permission: %v. Check the app’s notification settings.", err)
		}
	})
	allowed, err := d.service.CheckNotificationAuthorization()
	if err != nil || !allowed {
		return
	}
	if isPending != nil && !isPending() {
		return
	}
	send := d.service.SendNotification
	switch {
	case options.CategoryID == approvalNotificationCategory && !d.approvalActions:
		options.CategoryID = ""
		options.Body += "\nReview this request in Stack Orchestrator or the Stacks menu."
	case options.CategoryID != "":
		send = d.service.SendNotificationWithActions
	}
	if err := send(options); err != nil {
		log.Printf("Send desktop notification: %v", err)
		return
	}
	// The request can close while the system is posting the notification.
	if isPending != nil && !isPending() {
		d.dismissApproval(strings.TrimPrefix(options.ID, approvalNotificationPrefix))
	}
}

func (d *desktopNotifications) dismissApproval(id string) {
	if !d.ready.Load() {
		return
	}
	id = approvalNotificationPrefix + id
	_ = d.service.RemovePendingNotification(id)
	_ = d.service.RemoveDeliveredNotification(id)
}

// sendPlugin shows a desktop part's notification, with a button for each of
// its actions.
func (d *desktopNotifications) sendPlugin(plugin string, n desktopapi.Notification) {
	options := notifications.NotificationOptions{ID: pluginNotificationPrefix + plugin + "." + n.ID, Title: n.Title, Body: n.Body}
	if len(n.Actions) > 0 && d.ready.Load() {
		// Buttons belong to a category, so each notification has its own, which
		// its next send under the same ID replaces.
		category := notifications.NotificationCategory{ID: options.ID}
		for _, a := range n.Actions {
			category.Actions = append(category.Actions, notifications.NotificationAction{ID: a.ID, Title: a.Title})
		}
		if err := d.service.RegisterNotificationCategory(category); err != nil {
			log.Printf("Register a plugin's notification actions: %v", err)
		} else {
			options.CategoryID = category.ID
		}
	}
	d.post(options, nil)
}

// pluginNotificationAction returns the plugin, notification and action of the
// user's choice of an action on a desktop part's notification.
func pluginNotificationAction(result notifications.NotificationResult) (plugin, id, action string, ok bool) {
	response := result.Response
	rest, fromPlugin := strings.CutPrefix(response.ID, pluginNotificationPrefix)
	if result.Error != nil || !fromPlugin || response.ActionIdentifier == "" || response.ActionIdentifier == notifications.DefaultActionIdentifier {
		return "", "", "", false
	}
	plugin, id, ok = strings.Cut(rest, ".")
	return plugin, id, response.ActionIdentifier, ok
}

func notificationApproval(result notifications.NotificationResult) (id string, approve, ok bool) {
	response := result.Response
	if result.Error != nil || response.CategoryID != approvalNotificationCategory {
		return "", false, false
	}
	id, ok = strings.CutPrefix(response.ID, approvalNotificationPrefix)
	if !ok || id == "" {
		return "", false, false
	}
	switch response.ActionIdentifier {
	case approveNotificationAction:
		return id, true, true
	case denyNotificationAction:
		return id, false, true
	default:
		return "", false, false
	}
}

func agentDesktopMessage(event string, data any) (title, body string) {
	switch event {
	case server.NotifyEvent:
		if notice, ok := data.(server.Notice); ok {
			return "Stack Orchestrator", notice.Message
		}
	case server.ReviewEvent:
		if review, ok := data.(server.ReviewRequest); ok {
			return "Ready for review: " + review.Overlay, review.Summary
		}
	}
	return "", ""
}
