package server

import (
	"path/filepath"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
)

func (d *Deps) log() *approvals.AuditLog {
	d.auditOnce.Do(func() { d.auditLog = &approvals.AuditLog{Path: filepath.Join(d.AppDir, "mcp-audit.jsonl")} })
	return d.auditLog
}

// audit adds one call to the log and shows it in the app. A call is never
// refused because the log cannot be written; the app shows the failure.
func (d *Deps) audit(e approvals.AuditEntry) {
	if err := d.log().Append(e); err != nil {
		d.emit(NotifyEvent, Notice{Message: "The agent activity log could not be written: " + err.Error(), Tone: ToneError})
	}
	d.emit(AuditEvent, e)
}

// record writes a note that is not a tool call, such as a startup failure or
// an agent's progress report.
func (d *Deps) record(tool, outcome string) {
	d.audit(approvals.AuditEntry{Time: time.Now(), Client: "app", Tool: tool, Tier: "app", Outcome: outcome})
}
