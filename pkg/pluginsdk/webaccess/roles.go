// Package webaccess maps the web plugin's settings to roles for HTTP access
// and for the core's independent authorization of each forwarded call.
package webaccess

import (
	"slices"
	"strings"
)

// Roles lists the users in each role, by name.
type Roles struct {
	Admins, Operators, Viewers []string
}

// Role returns the greatest role assigned to user, or "" for no access.
func (r Roles) Role(user string) string {
	if user == "" {
		return ""
	}
	for _, group := range []struct {
		role  string
		users []string
	}{
		{"admin", r.Admins}, {"operator", r.Operators}, {"viewer", r.Viewers},
	} {
		if slices.ContainsFunc(group.users, func(name string) bool { return strings.TrimSpace(name) == user }) {
			return group.role
		}
	}
	return ""
}
