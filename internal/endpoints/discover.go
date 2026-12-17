// Package endpoints finds the HTTP endpoints a stack serves, probes them on an
// interval, and keeps how they have been doing.
package endpoints

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
)

// Sources of an endpoint.
const (
	// SourcePort is a port a service publishes on the host.
	SourcePort = "port"
	// SourceTraefik is a Host and PathPrefix rule of a Traefik router label.
	SourceTraefik = "traefik"
	// SourceConfig is one the stack's settings list.
	SourceConfig = "config"
)

// MaxEndpoints bounds the endpoints of a stack, so probing stays cheap.
const MaxEndpoints = 24

// Endpoint is a URL to probe.
type Endpoint struct {
	// ID is stable across refreshes, so an endpoint keeps its history.
	ID string `json:"id"`
	// Name is what to call it: the service for a port, the host and path for a
	// router, or the name the settings give.
	Name string `json:"name"`
	// Service is the Compose service that serves it, or "" when unknown.
	Service string `json:"service"`
	Source  string `json:"source"`
	URL     string `json:"url"`
	// ExpectedStatus is the status code that counts as up, or 0 for any below 500.
	ExpectedStatus int `json:"expectedStatus,omitempty"`
	// Trusted is whether an admin listed the URL in the stack's settings, so
	// probing it is not held back from any address. What discovery finds in
	// compose files, which may come from a repo's branch, is not.
	Trusted bool `json:"-"`
}

// Configured is an endpoint a stack's settings list.
type Configured struct {
	Name           string
	URL            string
	ExpectedStatus int
}

// nonHTTPPorts are container ports of databases, brokers and other services that
// do not speak HTTP, which are not probed.
var nonHTTPPorts = map[int]bool{
	21: true, 22: true, 23: true, 25: true, 53: true, 110: true, 143: true, 389: true, 445: true, 587: true, 993: true,
	995: true, 1433: true, 1521: true, 2181: true, 3306: true, 4222: true, 5432: true, 5672: true, 6379: true, 9092: true,
	11211: true, 27017: true,
}

// Discover lists the endpoints a stack's services serve: their published TCP
// ports, except those of services that are not HTTP, and the Host rules of
// Traefik routers in their labels. configured entries are added, or, when their
// URL is one found, set its name and expected status; with only set, nothing is
// discovered. At most MaxEndpoints are returned.
func Discover(services []compose.Service, configured []Configured, only bool) []Endpoint {
	var found []Endpoint
	if !only {
		for _, svc := range services {
			found = append(found, portEndpoints(svc)...)
			found = append(found, traefikEndpoints(svc)...)
		}
	}
	for _, c := range configured {
		if i := slices.IndexFunc(found, func(e Endpoint) bool { return e.URL == c.URL }); i >= 0 {
			if c.Name != "" {
				found[i].Name = c.Name
			}
			found[i].ExpectedStatus = c.ExpectedStatus
			found[i].Trusted = true
			continue
		}
		name := c.Name
		if name == "" {
			name = displayName(c.URL)
		}
		found = append(found, Endpoint{ID: configID(c.URL), Name: name, Source: SourceConfig, URL: c.URL, ExpectedStatus: c.ExpectedStatus, Trusted: true})
	}
	// Two routers or ports can name one URL.
	seen := map[string]bool{}
	out := make([]Endpoint, 0, len(found))
	for _, e := range found {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		out = append(out, e)
	}
	if len(out) > MaxEndpoints {
		out = out[:MaxEndpoints]
	}
	return out
}

func portEndpoints(svc compose.Service) []Endpoint {
	var out []Endpoint
	for _, p := range svc.Ports {
		if p.Protocol != "" && p.Protocol != "tcp" || nonHTTPPorts[p.Target] {
			continue
		}
		host := p.HostIP
		if ip := net.ParseIP(host); host == "" || ip == nil || ip.IsUnspecified() {
			host = "127.0.0.1"
		} else if ForbiddenAddress(host) {
			continue
		} else if ip.To4() == nil {
			host = "[" + host + "]"
		}
		scheme := "http"
		if p.Target == 443 || p.Target == 8443 {
			scheme = "https"
		}
		u := fmt.Sprintf("%s://%s:%d/", scheme, host, p.Published)
		out = append(out, Endpoint{ID: "port:" + svc.Name + ":" + strconv.Itoa(p.Published), Name: svc.Name + " :" + strconv.Itoa(p.Published), Service: svc.Name, Source: SourcePort, URL: u})
	}
	return out
}

var (
	routerLabel = regexp.MustCompile(`^traefik\.http\.routers\.([^.]+)\.(rule|tls|entrypoints)(\..*)?$`)
	hostRule    = regexp.MustCompile("Host\\(([^)]*)\\)")
	pathRule    = regexp.MustCompile("PathPrefix\\(`([^`]*)`\\)")
	quoted      = regexp.MustCompile("`([^`]+)`")
)

// traefikEndpoints reads the routers in a service's labels. Only these labels
// are looked at, and only the host and path of a rule are kept.
func traefikEndpoints(svc compose.Service) []Endpoint {
	rules := map[string]string{}
	secure := map[string]bool{}
	for key, value := range svc.Labels {
		m := routerLabel.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		switch m[2] {
		case "rule":
			if m[3] == "" {
				rules[m[1]] = value
			}
		case "tls":
			// tls=true, or any tls option such as tls.certresolver.
			if m[3] != "" || value == "true" {
				secure[m[1]] = true
			}
		case "entrypoints":
			if m[3] == "" && (strings.Contains(value, "websecure") || strings.Contains(value, "https")) {
				secure[m[1]] = true
			}
		}
	}
	var out []Endpoint
	for _, router := range slices.Sorted(maps.Keys(rules)) {
		rule := rules[router]
		path := "/"
		if m := pathRule.FindStringSubmatch(rule); m != nil && strings.HasPrefix(m[1], "/") {
			path = m[1]
		}
		scheme := "http"
		if secure[router] {
			scheme = "https"
		}
		for _, h := range hostRule.FindAllStringSubmatch(rule, -1) {
			for _, q := range quoted.FindAllStringSubmatch(h[1], -1) {
				host := q[1]
				if !validHost(host) {
					continue
				}
				u := scheme + "://" + host + path
				out = append(out, Endpoint{ID: "traefik:" + u, Name: host + strings.TrimSuffix(path, "/"), Service: svc.Name, Source: SourceTraefik, URL: u})
			}
		}
	}
	return out
}

// validHost is a plain host name or address: a rule with a pattern, or text
// that could change what the URL means, is left out.
func validHost(host string) bool {
	if host == "" || strings.ContainsAny(host, "{}*^$()[]\\/@:?#% \t") {
		return false
	}
	return !ForbiddenName(host) && !ForbiddenAddress(host)
}

// configID is a configured endpoint's ID: a hash of its URL rather than the
// URL, whose query may hold a token. IDs go to every dashboard viewer.
func configID(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return "config:" + hex.EncodeToString(sum[:8])
}

// Redact returns the URL as a dashboard may show it: with each query value
// replaced by "…", since a URL a user wrote may carry a token there. The probe
// still uses the whole URL.
func Redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw
	}
	keys := []string{}
	for part := range strings.SplitSeq(u.RawQuery, "&") {
		key, _, _ := strings.Cut(part, "=")
		keys = append(keys, key+"=…")
	}
	u.RawQuery = ""
	return u.String() + "?" + strings.Join(keys, "&")
}

func displayName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Host + strings.TrimSuffix(u.Path, "/")
}

// ValidURL checks an endpoint URL a user wrote: http or https, with a host, no
// credentials and no fragment. Probing sends no credentials, so a URL that holds
// some is refused rather than half used.
func ValidURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("endpoint %q is not a URL", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return fmt.Errorf("endpoint %q must be an http or https URL with a host", raw)
	}
	if u.User != nil {
		return fmt.Errorf("endpoint %q must not hold a user name or password: probes send no credentials", raw)
	}
	if u.Fragment != "" {
		return fmt.Errorf("endpoint %q must not have a fragment", raw)
	}
	return nil
}
