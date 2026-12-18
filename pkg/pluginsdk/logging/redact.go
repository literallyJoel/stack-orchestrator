package logging

import "regexp"

// SensitivePattern is shared with collectors that filter before storage.
// Producers must still leave credentials and private payloads out of entries.
const SensitivePattern = `(?i)\b(bearer|basic)\s+|password|passphrase|secret|authorization|cookie|token|api[_-]?key|private[_-]?key|://[^/\s]+:[^/\s]+@`

var sensitive = regexp.MustCompile(SensitivePattern)

// Redact removes common credentials before a viewer receives a record.
func (e *Entry) Redact() {
	if sensitive.MatchString(e.Marker) {
		e.Marker = "Event"
	}
	if sensitive.MatchString(e.Message) {
		e.Message = "[redacted]"
	}
	for key, value := range e.Fields {
		if sensitive.MatchString(key) || sensitive.MatchString(value) {
			e.Fields[key] = "[redacted]"
		}
	}
}
