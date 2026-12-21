package httpfetch

import (
	"net/http"
	"net/netip"
)

// TestingT is the part of testing.TB the test hooks below need.
type TestingT interface {
	Helper()
	Cleanup(func())
}

// The hooks below are for the tests of packages that fetch through
// Client, whose test servers listen on loopback with certificates of
// their own. Production code must not call them.

// UseBaseTransportForTest makes Client send its requests, robots.txt and
// tdmrep.json included, through base instead of the guarded default
// transport for the rest of the test - for instance the transport of an
// httptest TLS server, which trusts that server's certificate. The checks
// above it and the HTTP cache stay in place.
func UseBaseTransportForTest(t TestingT, base http.RoundTripper) {
	t.Helper()
	prevBase, prevRobots := polite.base, polite.robots.client.Transport
	polite.base = cachingTransport{base: base}
	polite.robots.client.Transport = userAgentTransport{base}
	t.Cleanup(func() {
		polite.base, polite.robots.client.Transport = prevBase, prevRobots
	})
}

// GuardDialsForTest runs the rest of the test with the production default
// (private addresses refused, whatever SetAllowPrivateAddresses said
// before), but treats the given addresses - loopback test servers standing
// in for public hosts - as public. Afterwards private addresses are
// allowed again, as the tests of such packages need them.
func GuardDialsForTest(t TestingT, public ...netip.AddrPort) {
	t.Helper()
	exempt := map[netip.AddrPort]bool{}
	for _, ap := range public {
		exempt[ap] = true
	}
	original := dialTargetPublic
	dialTargetPublic = func(ap netip.AddrPort) bool { return exempt[ap] || original(ap) }
	SetAllowPrivateAddresses(false)
	t.Cleanup(func() {
		dialTargetPublic = original
		SetAllowPrivateAddresses(true)
	})
}
