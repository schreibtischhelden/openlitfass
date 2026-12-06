package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// The test servers of this package listen on loopback, which the dial
// guard refuses by default. Tests that are not about the guard run with
// the operator's opt-in; the guard tests switch it off again (guardOn).
func TestMain(m *testing.M) {
	SetAllowPrivateAddresses(true)
	os.Exit(m.Run())
}

// guardOn runs the rest of the test with the production default (private
// addresses refused), but treats the given loopback test servers as public
// hosts.
func guardOn(t *testing.T, public ...*httptest.Server) {
	t.Helper()
	exempt := map[netip.AddrPort]bool{}
	for _, srv := range public {
		exempt[netip.MustParseAddrPort(srv.Listener.Addr().String())] = true
	}
	original := dialTargetPublic
	dialTargetPublic = func(ap netip.AddrPort) bool { return exempt[ap] || original(ap) }
	SetAllowPrivateAddresses(false)
	t.Cleanup(func() {
		dialTargetPublic = original
		SetAllowPrivateAddresses(true)
	})
}

// internalService is a service only reachable from the instance; it counts
// every request, robots.txt and tdmrep.json included.
func internalService(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"events":[{"id":"s","title":"Secret","start":"%s 10:00:00"}]}`, day(1))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// publisher is a public site whose handler answers the paths other than
// robots.txt and tdmrep.json.
func publisher(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestIsPublicAddress(t *testing.T) {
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

func TestPrivateAddressRefusedForSourceURL(t *testing.T) {
	// Arrange
	internal, hits := internalService(t)
	guardOn(t)

	// Act
	_, err := NewJSONSource(jsonCfg(internal.URL + "/secret.json")).Fetch(context.Background())

	// Assert
	if privateAddressError(err) == nil || hits.Load() != 0 {
		t.Fatalf("err = %v, internal requests = %d; want a refused connection and no request", err, hits.Load())
	}
	if !strings.Contains(err.Error(), "127.0.0.1") || !strings.Contains(err.Error(), "allowPrivateAddresses") {
		t.Errorf("err = %v; want the address and the setting named", err)
	}
	if reason := BlockReason(err); reason != "" {
		t.Errorf("BlockReason = %q; a refused address is a failure, not a publisher's opt-out", reason)
	}
}

func TestPrivateAddressRefusedForRedirect(t *testing.T) {
	// Arrange
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/secret.json", http.StatusFound)
	})
	guardOn(t, pub)

	// Act
	evs, err := NewJSONSource(jsonCfg(pub.URL + "/events.json")).Fetch(context.Background())

	// Assert
	if privateAddressError(err) == nil || len(evs) != 0 || hits.Load() != 0 {
		t.Fatalf("err = %v, events = %d, internal requests = %d; want the redirect refused", err, len(evs), hits.Load())
	}
	if reason := BlockReason(err); reason != "" {
		t.Errorf("BlockReason = %q; a refused address is a failure, not a publisher's opt-out", reason)
	}
}

func TestPrivateAddressRefusedForRedirectWithRobotsIgnored(t *testing.T) {
	// Arrange: without the robots.txt request, tdmrep.json is the first
	// request to the redirect target.
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/secret.json", http.StatusFound)
	})
	guardOn(t, pub)

	// Act
	_, err := NewJSONSource(jsonCfg(pub.URL + "/events.json")).Fetch(withRobotsIgnored(context.Background()))

	// Assert
	if privateAddressError(err) == nil || hits.Load() != 0 {
		t.Fatalf("err = %v, internal requests = %d; want the redirect refused", err, hits.Load())
	}
}

func TestPrivateAddressRefusedForNextPath(t *testing.T) {
	// Arrange
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"next":%q,"events":[{"id":"1","title":"Public","start":"%s 10:00:00"}]}`, internal.URL+"/secret.json", day(1))
	})
	guardOn(t, pub)

	// Act
	evs, err := NewJSONSource(jsonCfg(pub.URL + "/events.json")).Fetch(context.Background())

	// Assert: the first page is kept, as for any later page that fails.
	if err != nil || len(evs) != 1 || evs[0].Title != "Public" || hits.Load() != 0 {
		t.Fatalf("err = %v, events = %+v, internal requests = %d; want only the public page", err, evs, hits.Load())
	}
}

func TestPrivateAddressRefusedForCollectedItemURL(t *testing.T) {
	// Arrange
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<html><body><a class="more" href="%s/admin">1</a></body></html>`, internal.URL)
	})
	guardOn(t, pub)
	cfg := stepConfig(t, `{
  "type": "html",
  "steps": [{
    "url": "`+pub.URL+`/list",
    "collect": { "links": { "selector": "a.more", "attr": "href" } }
  }],
  "url": "{item}",
  "forEach": { "var": "links" },`+widgetItemFields+`
}`)

	// Act
	evs, err := newStepSource(cfg, newTypedSource).Fetch(context.Background())

	// Assert
	if privateAddressError(err) == nil || len(evs) != 0 || hits.Load() != 0 {
		t.Fatalf("err = %v, events = %d, internal requests = %d; want the collected link refused", err, len(evs), hits.Load())
	}
}

func TestPrivateAddressesAllowedWithSwitch(t *testing.T) {
	// Arrange
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/events.json", http.StatusFound)
	})
	guardOn(t, pub)
	SetAllowPrivateAddresses(true)

	// Act
	evs, err := NewJSONSource(jsonCfg(pub.URL + "/events.json")).Fetch(context.Background())

	// Assert
	if err != nil || len(evs) != 1 || hits.Load() == 0 {
		t.Fatalf("err = %v, events = %d, internal requests = %d; want the source in the own network fetched", err, len(evs), hits.Load())
	}
}
