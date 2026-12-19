package main

import (
	"net/http/httptest"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Web identity", func() {
	ginkgo.Context("identifies the user behind each request", func() {
		s := settings{TrustedProxies: []string{"10.0.0.5", "::1"}, UserHeader: "X-User"}
		for _, tc := range []struct {
			name, remote, header string
			want                 string // "" when the request is refused
		}{
			{"this machine is the owner", "127.0.0.1:5000", "", owner},
			{"an IPv4 loopback in IPv6 form is this machine", "[::ffff:127.0.0.1]:5000", "", owner},
			{"a trusted proxy names the user", "10.0.0.5:5000", "ana@example.com", "ana@example.com"},
			{"a trusted proxy that names nobody is refused, even on this machine", "[::1]:5000", "", ""},
			{"a header from any other address is ignored", "192.168.1.9:5000", "root", ""},
			{"a header from this machine, unless it is a proxy, is ignored", "127.0.0.1:5000", "ana@example.com", owner},
			{"another machine with no header is refused", "192.168.1.9:5000", "", ""},
		} {
			ginkgo.It(tc.name, func() {
				r := httptest.NewRequest("GET", "/", nil)
				r.RemoteAddr = tc.remote
				if tc.header != "" {
					r.Header.Set("X-User", tc.header)
				}
				got, err := s.user(r)
				Expect(got.name).To(Equal(tc.want))
				Expect((err == nil)).To(Equal((tc.want != "")))
			})
		}
	})
})
