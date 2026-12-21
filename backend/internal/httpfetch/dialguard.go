package httpfetch

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"
)

// A source URL, a redirect, a json nextPath or a link collected from a
// publisher's page can name any host. Without a check, a publisher (or
// whoever controls its feed) could make the instance request services that
// are only reachable from where it runs - a cloud metadata endpoint, an
// admin interface in the same network - and publish what they answer.
// guardedTransport therefore refuses to connect to addresses that are not
// public, unless the operator allows them (SetAllowPrivateAddresses).

var allowPrivateAddresses atomic.Bool

// SetAllowPrivateAddresses lets source requests reach loopback, private
// and link-local addresses (instance.json allowPrivateAddresses,
// OL_ALLOW_PRIVATE_ADDRESSES) - for sources inside the operator's own
// network. Off by default.
func SetAllowPrivateAddresses(on bool) { allowPrivateAddresses.Store(on) }

// PrivateAddressError means a request was not made because it would have
// connected to an address that is not public. It is an ordinary failure of
// the source, not a publisher's opt-out.
type PrivateAddressError struct {
	Address string // the IP address that was about to be dialled
}

func (e *PrivateAddressError) Error() string {
	return fmt.Sprintf("refusing to connect to %s: not a public address (loopback, private or link-local); "+
		"set allowPrivateAddresses in instance.json or OL_ALLOW_PRIVATE_ADDRESSES=true if the source is in your own network", e.Address)
}

// privateAddressError returns the *PrivateAddressError in err's chain, or
// nil.
func privateAddressError(err error) *PrivateAddressError {
	var p *PrivateAddressError
	if errors.As(err, &p) {
		return p
	}
	return nil
}

var (
	// cgnat is the shared address space of carrier-grade NAT (RFC 6598),
	// which also hosts provider-internal services.
	cgnat = netip.MustParsePrefix("100.64.0.0/10")
	// thisNetwork (RFC 791) is not routable; Linux treats parts of it as
	// the local host.
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	// nat64 is the well-known prefix that embeds an IPv4 address in its
	// last four bytes (RFC 6052).
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
)

// isPublicAddress reports whether addr is neither loopback, private
// (RFC 1918, fc00::/7), link-local, carrier-grade NAT, unspecified nor
// multicast. IPv4 addresses mapped into IPv6 are judged as IPv4.
func isPublicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	if addr.Is6() && nat64.Contains(addr) {
		b := addr.As16()
		addr = netip.AddrFrom4([4]byte(b[12:]))
	}
	switch {
	case !addr.IsValid(),
		addr.IsUnspecified(),
		addr.IsLoopback(),
		addr.IsPrivate(),
		addr.IsLinkLocalUnicast(),
		addr.IsMulticast(),
		cgnat.Contains(addr),
		thisNetwork.Contains(addr):
		return false
	}
	return true
}

// dialTargetPublic decides for guardDial. Tests replace it to stand in a
// loopback test server for a public host.
var dialTargetPublic = func(ap netip.AddrPort) bool { return isPublicAddress(ap.Addr()) }

// guardDial is a net.Dialer.Control function. It sees the IP address that
// is actually dialled - after DNS resolution, for every redirect hop and
// every connection attempt - so a host name that resolves to an internal
// address (DNS rebinding included) is caught as well.
func guardDial(_, address string, _ syscall.RawConn) error {
	if allowPrivateAddresses.Load() {
		return nil
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return &PrivateAddressError{Address: address}
	}
	if !dialTargetPublic(ap) {
		return &PrivateAddressError{Address: ap.Addr().String()}
	}
	return nil
}

// guardedTransport is http.DefaultTransport (proxy from the environment,
// TLS and timeouts unchanged) with a dialler that refuses non-public
// addresses. With a proxy configured the proxy's address is checked, not
// the target's: the proxy then decides what can be reached.
func guardedTransport() http.RoundTripper {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   guardDial,
	}
	tr.DialContext = dialer.DialContext
	return tr
}
