package main

import (
	"fmt"

	"github.com/onsi/ginkgo/v2"
)

var _ = ginkgo.Describe("Migration validation", func() {
	ginkgo.Context("rejects commands that the gate cannot run", func() {
		services := []string{"api", "web"}
		tests := []struct {
			name    string
			service string
			command []string
			ok      bool
		}{
			{"a service of the stack and a command", "api", []string{"php", "artisan", "migrate"}, true},
			{"a service the stack does not have", "worker", []string{"migrate"}, false},
			{"no service", "", []string{"migrate"}, false},
			{"no command", "api", nil, false},
			{"a command with no program", "api", []string{"", "migrate"}, false},
		}
		for _, tt := range tests {
			ginkgo.It(tt.name, func() {
				if err := validate(services, tt.service, tt.command); (err == nil) != tt.ok {
					ginkgo.Fail(fmt.Sprintf("validate error = %v, want ok = %v", err, tt.ok))
				}
			})
		}
	})
})
