package approvals

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

var sensitiveKeys = []string{"token", "secret", "password", "credential", "key"}

// Summarise keeps the audit log compact. Only the approval prompt needs
// every target and the complete arguments.
func Summarise(args map[string]any) string {
	return describe(args, false)
}

// ReviewDetails redacts the same fields as the audit log without cutting
// off targets in a batch or splitting a long identifier.
func ReviewDetails(args map[string]any) string {
	return describe(args, true)
}

func describe(args map[string]any, review bool) string {
	parts := make([]string, 0, len(args))
	for _, name := range slices.Sorted(maps.Keys(args)) {
		value := summaryValue(name, args[name])
		var display string
		switch v := value.(type) {
		case envNames:
			display = "[" + strings.Join(v, ", ") + "]"
		case redacted:
			display = string(v)
		default:
			if review {
				b, _ := json.MarshalIndent(v, "", "  ")
				display = string(b)
			} else {
				b, _ := json.Marshal(v)
				display = string(b)
			}
		}
		if !review {
			display = Abbreviate(display)
		}
		parts = append(parts, fmt.Sprintf("%s: %s", name, display))
	}
	return strings.Join(parts, ", ")
}

// Abbreviate limits an audit preview to 160 characters, including ones
// that occupy more than a byte in UTF-8.
func Abbreviate(s string) string {
	n := 0
	for i := range s {
		if n == 160 {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

type envNames []string
type redacted string

func summaryValue(name string, value any) any {
	name = strings.ToLower(name)
	if name == "env" {
		entries, _ := value.(map[string]any)
		return envNames(slices.Sorted(maps.Keys(entries)))
	}
	for _, key := range sensitiveKeys {
		if strings.Contains(name, key) {
			return redacted("[redacted]")
		}
	}
	switch v := value.(type) {
	case map[string]any:
		obj := make(map[string]any, len(v))
		for k, child := range v {
			obj[k] = summaryValue(k, child)
		}
		return obj
	case []any:
		list := make([]any, len(v))
		for i, child := range v {
			list[i] = summaryValue("", child)
		}
		return list
	default:
		return v
	}
}
