package pagemeta

import (
	"errors"
	"net"
	"net/netip"
	"syscall"
)

// errBlockedAddress is returned when a connection target is not a publicly
// routable address on an allowed port. It deliberately carries no address or
// URL: errors from this package must not leak the fetched URL.
var errBlockedAddress = errors.New("connection target is not allowed")

// deniedIPv4 lists the IPv4 ranges that are never fetched. netip's
// IsGlobalUnicast is true for most of them (100.64.0.0/10, 192.0.0.0/24,
// 198.18.0.0/15, 240.0.0.0/4, the documentation ranges), so they have to be
// listed explicitly. IsGlobalUnicast is still required on top of this list.
var deniedIPv4 = mustPrefixes(
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
)

// allowedIPv6 is the only IPv6 range that is fetched: global unicast. Using an
// allow list means ranges that are not enumerated here (including ones
// assigned in the future) are rejected rather than let through. NAT64
// (64:ff9b::/96), unique local, link-local and multicast all lie outside it.
var allowedIPv6 = netip.MustParsePrefix("2000::/3")

// deniedIPv6 carves the ranges that must not be fetched out of allowedIPv6.
var deniedIPv6 = mustPrefixes(
	"2001::/23",     // IETF protocol assignments, including Teredo
	"2001:db8::/32", // documentation
	"2002::/16",     // 6to4, embeds an IPv4 address
	"3fff::/20",     // documentation (RFC 9637)
)

func mustPrefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func containsAny(prefixes []netip.Prefix, addr netip.Addr) bool {
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// defaultCheck decides whether the fetcher may connect to ap. It is given the
// address after name resolution, so a hostname that resolves to a private
// address is rejected the same way as an IP literal. Only ports 80 and 443
// are allowed, which keeps the fetcher from probing other services.
func defaultCheck(ap netip.AddrPort) error {
	if port := ap.Port(); port != 80 && port != 443 {
		return errBlockedAddress
	}
	// An IPv4-mapped IPv6 address (::ffff:a.b.c.d) is judged as the IPv4
	// address it stands for.
	addr := ap.Addr().Unmap().WithZone("")
	if addr.Is4() {
		if !addr.IsGlobalUnicast() || containsAny(deniedIPv4, addr) {
			return errBlockedAddress
		}
		return nil
	}
	if !allowedIPv6.Contains(addr) || containsAny(deniedIPv6, addr) {
		return errBlockedAddress
	}
	return nil
}

// controlFunc adapts check to net.Dialer.Control. Control runs for every
// connection attempt after name resolution, including each redirect hop and
// each address of a multi-address host, so a DNS answer cannot change between
// the check and the connect.
func controlFunc(check func(netip.AddrPort) error) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return errBlockedAddress
		}
		return check(ap)
	}
}

// newDialer returns a dialer whose connections all pass check.
func newDialer(check func(netip.AddrPort) error) *net.Dialer {
	return &net.Dialer{
		Timeout: dialTimeout,
		Control: controlFunc(check),
	}
}
