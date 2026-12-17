package desktop

import (
	"fmt"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

var _ = ginkgo.Describe("Desktop notifications", func() {
	ginkgo.It("require the full delay for long requests", func() {
		for _, summary := range []string{"first\nsecond", strings.Repeat("x", 200)} {
			Expect(needsWindow(approvals.Request{Summary: summary})).To(BeTrue(), "offered a decision on a cropped notification")
		}
		Expect(needsWindow(approvals.Request{Tool: "stack_up", Client: "agent", Summary: "stack: demo"})).To(BeFalse(), "simple request lost notification actions")
	})

	ginkgo.Context("require an explicit approval action", func() {
		for _, tt := range []struct {
			name, category, id, action string
			approve, ok                bool
		}{
			{"approve", approvalNotificationCategory, "approval-request", approveNotificationAction, true, true},
			{"deny", approvalNotificationCategory, "approval-request", denyNotificationAction, false, true},
			{"banner click", approvalNotificationCategory, "approval-request", notifications.DefaultActionIdentifier, false, false},
			{"different category", "job", "approval-request", approveNotificationAction, false, false},
			{"unrelated notification", approvalNotificationCategory, "job-1", approveNotificationAction, false, false},
			{"empty approval ID", approvalNotificationCategory, "approval-", approveNotificationAction, false, false},
		} {
			ginkgo.It(tt.name, func() {
				id, approve, ok := notificationApproval(notifications.NotificationResult{
					Response: notifications.NotificationResponse{ID: tt.id, CategoryID: tt.category, ActionIdentifier: tt.action},
				})
				if approve != tt.approve || ok != tt.ok || (ok && id != "request") {
					ginkgo.Fail(fmt.Sprintf("decision = (%q, %t, %t)", id, approve, ok))
				}
			})
		}
	})

	ginkgo.Context("identify the plugin that sent the notification", func() {
		for _, tt := range []struct {
			name, id, action     string
			plugin, notification string
			ok                   bool
		}{
			{"action", "plugin.mcp.relay.1", "allow", "mcp", "relay.1", true},
			{"banner click", "plugin.mcp.relay.1", notifications.DefaultActionIdentifier, "", "", false},
			{"the app's own", "approval-request", "allow", "", "", false},
		} {
			ginkgo.It(tt.name, func() {
				plugin, id, action, ok := pluginNotificationAction(notifications.NotificationResult{
					Response: notifications.NotificationResponse{ID: tt.id, ActionIdentifier: tt.action},
				})
				if ok != tt.ok || plugin != tt.plugin || id != tt.notification || (ok && action != tt.action) {
					ginkgo.Fail(fmt.Sprintf("got (%q, %q, %q, %t)", plugin, id, action, ok))
				}
			})
		}
	})
})
