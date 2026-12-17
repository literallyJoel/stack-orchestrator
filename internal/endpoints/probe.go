package endpoints

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"
)

const (
	// ProbeTimeout is how long a probe waits for an answer.
	ProbeTimeout = 5 * time.Second
	maxRedirects = 3
)

// Result is one probe's outcome.
type Result struct {
	At         time.Time
	StatusCode int
	Latency    time.Duration
	// Err is a short reason the probe got no answer, or "".
	Err string
	// CertNotAfter is when the server's certificate expires, for https.
	CertNotAfter *time.Time
}

// Up is whether the endpoint answered as it should: with the expected status
// code, or with any below 500 when none is set.
func (r Result) Up(expected int) bool {
	if r.Err != "" || r.StatusCode == 0 {
		return false
	}
	if expected > 0 {
		return r.StatusCode == expected
	}
	return r.StatusCode < 500
}

// NewClient returns the client probes use. It sends no Authorization header,
// cookies or custom headers, uses no proxy, follows at most three redirects and
// only to the same host, and stops at a redirect to another or one whose URL
// holds a user name or password (Go would turn that into Basic authentication).
// A certificate that does not verify does not fail the probe: the point is
// whether the endpoint answers, and what the certificate says is read from it.
//
// A probe of a discovered endpoint (one that is not Trusted) refuses to connect
// to the addresses ForbiddenAddress names, checked on the address each
// connection is about to use, so a name that resolves to one is refused too.
func NewClient() *http.Client {
	return &http.Client{
		Timeout: ProbeTimeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
			DialContext:       dial,
			// #nosec G402 -- The probe sends no credentials and trusts nothing it reads except the status code and the certificate's expiry.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects || req.URL.Hostname() != via[0].URL.Hostname() || req.URL.User != nil {
				return http.ErrUseLastResponse
			}
			req.Header.Del("Authorization")
			return nil
		},
	}
}

type restrictedKey struct{}

// dial connects as the probe's transport does, refusing the forbidden
// addresses when the request is for a discovered endpoint. The check is in the
// dialer's Control, which sees the address after the name is resolved, so a name
// that changes its answer between lookups cannot get past it.
func dial(ctx context.Context, network, address string) (net.Conn, error) {
	d := &net.Dialer{Timeout: ProbeTimeout}
	if restricted, _ := ctx.Value(restrictedKey{}).(bool); restricted {
		if host, _, err := net.SplitHostPort(address); err == nil && ForbiddenName(host) {
			return nil, errForbidden
		}
		d.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil || ForbiddenAddress(host) {
				return errForbidden
			}
			return nil
		}
	}
	return d.DialContext(ctx, network, address)
}

// Probe makes a GET request to the endpoint's URL. An endpoint that is not
// Trusted is not probed at an address ForbiddenAddress names.
func Probe(ctx context.Context, client *http.Client, ep Endpoint, now func() time.Time) Result {
	res := Result{At: now()}
	ctx = context.WithValue(ctx, restrictedKey{}, !ep.Trusted)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.URL, nil)
	if err != nil {
		res.Err = "invalid URL"
		return res
	}
	req.Header.Set("User-Agent", "stack-orchestrator-probe")
	req.Header.Set("Accept", "*/*")
	start := time.Now()
	resp, err := client.Do(req) // #nosec G704 -- Endpoints come from the stack's own configuration and are admin-set; the request carries no credentials.
	res.Latency = time.Since(start)
	if err != nil {
		res.Err = reason(err)
		return res
	}
	defer func() { _ = resp.Body.Close() }()
	// Read a little so the connection ends cleanly; the body is not kept.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	res.StatusCode = resp.StatusCode
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		expires := resp.TLS.PeerCertificates[0].NotAfter
		res.CertNotAfter = &expires
	}
	return res
}

// reason names why a request failed in a few words. The error's own text is not
// used: it holds the URL.
func reason(err error) string {
	var dns *net.DNSError
	var tlsErr *tls.RecordHeaderError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return "timed out"
	case errors.Is(err, errForbidden):
		return "address not allowed"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &dns):
		return "name not found"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "connection reset"
	case errors.As(err, &tlsErr):
		return "not an https server"
	}
	return "request failed"
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}
