package endpoints

import (
	"errors"
	"net/netip"
	"strings"
)

// errForbidden is why a probe was not made.
var errForbidden = errors.New("address not allowed")

// metadataNames are the names cloud providers give the instance metadata
// service, whose answers hold credentials.
var metadataNames = []string{
	"metadata.google.internal", "metadata.goog", "metadata", "instance-data", "instance-data.ec2.internal",
	"metadata.tencentyun.com", "metadata.azure.com",
}

// forbiddenPrefixes are the address ranges a discovered endpoint is not probed
// at: link-local addresses, which hold the metadata services of the clouds
// (169.254.169.254 and fe80::/10), Alibaba's (100.100.100.200), Oracle's old
// one (192.0.0.192) and AWS's IPv6 one (fd00:ec2::254).
var forbiddenPrefixes = []netip.Prefix{
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("100.100.100.200/32"),
	netip.MustParsePrefix("192.0.0.192/32"),
	netip.MustParsePrefix("fd00:ec2::254/128"),
}

// ForbiddenAddress is whether discovered endpoints are not probed at the IP
// address host: link-local, a cloud's metadata service, or unspecified (0.0.0.0
// and ::). Loopback and private addresses are fine: a service that publishes a
// port is probed on the host's loopback. A host that is not an IP address is not
// forbidden here; a name is checked on the addresses it resolves to.
func ForbiddenAddress(host string) bool {
	host = strings.Trim(host, "[]")
	// A zone, as in fe80::1%eth0, does not change the address.
	host, _, _ = strings.Cut(host, "%")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return true
	}
	for _, p := range forbiddenPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// ForbiddenName is whether host is a name cloud providers give their instance
// metadata service.
func ForbiddenName(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, n := range metadataNames {
		if host == n {
			return true
		}
	}
	return false
}
