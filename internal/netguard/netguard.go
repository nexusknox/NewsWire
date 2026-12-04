// Package netguard decides which network destinations NewsWire may contact.
//
// Feed URLs are supplied by administrators and feeds themselves link to
// other URLs, so outgoing requests must never reach loopback, private,
// link-local or other internal addresses (server-side request forgery).
// Checking the hostname when a URL is saved is not enough: DNS can resolve
// differently later (DNS rebinding) and redirects can point anywhere. The
// dial-time check in DialControl inspects the actual IP being connected to.
package netguard

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
)

// ErrBlocked is returned when a connection to a non-public address is refused.
var ErrBlocked = errors.New("destination address is not public")

// blockedPrefixes are special-purpose ranges not covered by the netip
// helpers used in IsPublicIP.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier-grade NAT (RFC 6598)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation (TEST-NET-1)
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation (TEST-NET-2)
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation (TEST-NET-3)
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, incl. broadcast
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64: could map to internal IPv4
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local-use NAT64
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("2002::/16"),       // 6to4: embeds arbitrary IPv4
}

// IsPublicIP reports whether ip is a globally routable unicast address that
// is safe to connect to.
func IsPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap() // treat ::ffff:127.0.0.1 as 127.0.0.1
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// DialControl is a net.Dialer Control function that refuses connections to
// non-public addresses. It runs after DNS resolution, for every connection
// attempt, including those made while following redirects.
func DialControl(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("netguard: %w", err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("netguard: unexpected dial address %q: %w", address, err)
	}
	if !IsPublicIP(ip) {
		return fmt.Errorf("netguard: %s: %w", ip, ErrBlocked)
	}
	return nil
}
