package httpfetch

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
)

func TestIsPublicAddress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		addr string
		want bool
	}{
		{"93.184.216.34", true},
		{"2606:2800:220:1:248:1893:25c8:1946", true},
		{"127.0.0.1", false},
		{"127.8.9.10", false},
		{"::1", false},
		{"10.1.2.3", false},
		{"172.16.0.1", false},
		{"172.32.0.1", true},
		{"192.168.1.1", false},
		{"fd12:3456::1", false},
		{"169.254.169.254", false},
		{"fe80::1", false},
		{"100.64.0.1", false},
		{"100.128.0.1", true},
		{"0.0.0.0", false},
		{"0.1.2.3", false},
		{"::", false},
		{"224.0.0.1", false},
		{"ff02::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:93.184.216.34", true},
		{"64:ff9b::7f00:1", false},
		{"64:ff9b::5db8:d822", true},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			// Act
			got := isPublicAddress(netip.MustParseAddr(tt.addr))

			// Assert
			if got != tt.want {
				t.Errorf("isPublicAddress(%s) = %t, want %t", tt.addr, got, tt.want)
			}
		})
	}
}

func TestClientRefusesAPrivateAddress(t *testing.T) {
	t.Parallel()
	// Arrange
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)
	client := guardedClient()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}

	// Assert
	if privateAddressError(err) == nil || hits.Load() != 0 {
		t.Fatalf("err = %v, requests = %d; want a refused connection and no request", err, hits.Load())
	}
	if reason := BlockReason(err); reason != "" {
		t.Errorf("BlockReason = %q; a refused address is a failure, not a publisher's opt-out", reason)
	}
}

func TestClientReachesAnAddressTreatedAsPublic(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }))
	t.Cleanup(srv.Close)
	client := guardedClient(netip.MustParseAddrPort(srv.Listener.Addr().String()))
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	resp, err := client.Do(req)

	// Assert
	if err != nil {
		t.Fatalf("err = %v, want the request made", err)
	}
	_ = resp.Body.Close()
}

// guardedClient is a client with the production dial guard that treats
// the given addresses - loopback test servers standing in for public
// hosts - as public.
func guardedClient(public ...netip.AddrPort) *http.Client {
	isPublic := func(ap netip.AddrPort) bool { return slices.Contains(public, ap) || isPublicAddrPort(ap) }
	return &http.Client{Transport: newPoliteTransport(guardedTransport(false, isPublic)), CheckRedirect: checkRedirect}
}

func TestNewRefusesPrivateAddressesByDefault(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		opts      []Option
		wantError bool
	}{
		{"default", nil, true},
		{"allowed", []Option{WithPrivateAddresses(true)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }))
			t.Cleanup(srv.Close)
			req, err := http.NewRequestWithContext(WithRobotsIgnored(WithTDMIgnored(context.Background())), http.MethodGet, srv.URL+"/events", nil)
			if err != nil {
				t.Fatal(err)
			}

			// Act
			resp, err := New(tt.opts...).Do(req)
			if err == nil {
				_ = resp.Body.Close()
			}

			// Assert
			if got := privateAddressError(err) != nil; got != tt.wantError {
				t.Errorf("err = %v, want a refused address: %v", err, tt.wantError)
			}
		})
	}
}
