package main

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/authhttp"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/webaccess"
)

// settings are the plugin's settings (plugin.json).
type settings struct {
	webaccess.Roles
	Port int
	// DashboardOnly limits every browser, an admin's too, to the dashboard
	// (pkg/pluginsdk/webaccess/dashboard.go). It is read for each request, and the
	// core reads its own copy for each call.
	DashboardOnly         bool
	DashboardPullRequests bool
	// TrustedProxies are the addresses of the reverse proxies whose UserHeader
	// is believed.
	TrustedProxies []string
	UserHeader     string
}

// owner is the user of a connection from this machine that nothing else names.
const owner = "owner"

var errNoUser = errors.New("the request does not say who is making it")

// A local socket must reconnect if the way we identified it changes.
// Identities verified by another plugin have no local address and are independent of proxies.
type identity struct {
	name      string
	localAddr netip.Addr
	header    string
}

// Browsers load their navigation, permissions and cards at startup.
type browserAccess struct {
	role                        string
	dashboardOnly, pullRequests bool
}

func (s settings) access(id identity) browserAccess {
	return browserAccess{s.role(id), s.DashboardOnly, s.DashboardOnly && s.DashboardPullRequests}
}

func (s settings) role(id identity) string {
	if id.localAddr.IsValid() {
		viaProxy := id.header != ""
		if s.trusts(id.localAddr) != viaProxy || viaProxy && !strings.EqualFold(id.header, s.UserHeader) {
			return ""
		}
	}
	return s.Role(id.name)
}

// user says who a request is from, or errNoUser:
//
//  1. a request from a trusted proxy is from the user the proxy's header names,
//     and from nobody without one, so a proxy on this machine cannot turn its
//     unsigned requests into the owner;
//  2. any other request from this machine is from the owner.
//
// Nothing else is trusted, so a header from any other address is ignored. This
// is for the listener on 127.0.0.1; the private socket has its own identifier.
func (s settings) user(r *http.Request) (identity, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return identity{}, err
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return identity{}, err
	}
	addr = addr.Unmap()
	if s.trusts(addr) {
		if user := strings.TrimSpace(r.Header.Get(s.UserHeader)); user != "" {
			return identity{name: user, localAddr: addr, header: s.UserHeader}, nil
		}
		return identity{}, errNoUser
	}
	if addr.IsLoopback() {
		return identity{name: owner, localAddr: addr}, nil
	}
	return identity{}, errNoUser
}

func relayUser(r *http.Request) (identity, error) {
	name := authhttp.User(r)
	if name == "" || name == owner {
		return identity{}, errNoUser
	}
	return identity{name: name}, nil
}

// localUser is the identifier for the listener on 127.0.0.1.
func (w *web) localUser(r *http.Request) (identity, error) { return w.settings().user(r) }

func (s settings) trusts(addr netip.Addr) bool {
	for _, field := range s.TrustedProxies {
		if proxy, err := netip.ParseAddr(strings.TrimSpace(field)); err == nil && proxy.Unmap() == addr {
			return true
		}
	}
	return false
}
