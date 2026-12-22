package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"openlitfass/backend/internal/httpfetch"
)

func TestPrivateAddressRefusedForSourceURL(t *testing.T) {
	t.Parallel()
	// Arrange
	internal, hits := internalService(t)
	run := Run{Client: guardedClient(), Clock: testClock}

	// Act
	_, err := newJSONSource(jsonCfg(internal.URL+"/secret.json"), run).Fetch(context.Background())

	// Assert
	if privateAddressError(err) == nil || hits.Load() != 0 {
		t.Fatalf("err = %v, internal requests = %d; want a refused connection and no request", err, hits.Load())
	}
	if !strings.Contains(err.Error(), "127.0.0.1") || !strings.Contains(err.Error(), "allowPrivateAddresses") {
		t.Errorf("err = %v; want the address and the setting named", err)
	}
	if reason := httpfetch.BlockReason(err); reason != "" {
		t.Errorf("BlockReason = %q; a refused address is a failure, not a publisher's opt-out", reason)
	}
}

func TestPrivateAddressRefusedForRedirect(t *testing.T) {
	t.Parallel()
	// Arrange
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/secret.json", http.StatusFound)
	})
	run := Run{Client: guardedClient(pub), Clock: testClock}

	// Act
	evs, err := newJSONSource(jsonCfg(pub.URL+"/events.json"), run).Fetch(context.Background())

	// Assert
	if privateAddressError(err) == nil || len(evs) != 0 || hits.Load() != 0 {
		t.Fatalf("err = %v, events = %d, internal requests = %d; want the redirect refused", err, len(evs), hits.Load())
	}
	if reason := httpfetch.BlockReason(err); reason != "" {
		t.Errorf("BlockReason = %q; a refused address is a failure, not a publisher's opt-out", reason)
	}
}

func TestPrivateAddressRefusedForRedirectWithRobotsIgnored(t *testing.T) {
	t.Parallel()
	// Arrange: without the robots.txt request, tdmrep.json is the first
	// request to the redirect target.
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/secret.json", http.StatusFound)
	})
	run := Run{Client: guardedClient(pub), Clock: testClock}

	// Act
	_, err := newJSONSource(jsonCfg(pub.URL+"/events.json"), run).Fetch(httpfetch.WithRobotsIgnored(context.Background()))

	// Assert
	if privateAddressError(err) == nil || hits.Load() != 0 {
		t.Fatalf("err = %v, internal requests = %d; want the redirect refused", err, hits.Load())
	}
}

func TestPrivateAddressRefusedForNextPath(t *testing.T) {
	t.Parallel()
	// Arrange
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"next":%q,"events":[{"id":"1","title":"Public","start":"%s 10:00:00"}]}`, internal.URL+"/secret.json", day(1))
	})
	run := Run{Client: guardedClient(pub), Clock: testClock}

	// Act
	evs, err := newJSONSource(jsonCfg(pub.URL+"/events.json"), run).Fetch(context.Background())

	// Assert: the first page is kept, as for any later page that fails.
	if err != nil || len(evs) != 1 || evs[0].Title != "Public" || hits.Load() != 0 {
		t.Fatalf("err = %v, events = %+v, internal requests = %d; want only the public page", err, evs, hits.Load())
	}
}

func TestPrivateAddressRefusedForCollectedItemURL(t *testing.T) {
	t.Parallel()
	// Arrange
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<html><body><a class="more" href="%s/admin">1</a></body></html>`, internal.URL)
	})
	run := Run{Client: guardedClient(pub), Clock: testClock}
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
	evs, err := newStepSource(cfg, newTypedSource, run).Fetch(context.Background())

	// Assert
	if privateAddressError(err) == nil || len(evs) != 0 || hits.Load() != 0 {
		t.Fatalf("err = %v, events = %d, internal requests = %d; want the collected link refused", err, len(evs), hits.Load())
	}
}

func TestPrivateAddressesAllowedWithSwitch(t *testing.T) {
	t.Parallel()
	// Arrange
	internal, hits := internalService(t)
	pub := publisher(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/events.json", http.StatusFound)
	})

	// Act
	evs, err := newJSONSource(jsonCfg(pub.URL+"/events.json"), runAt(testClock)).Fetch(context.Background())

	// Assert
	if err != nil || len(evs) != 1 || hits.Load() == 0 {
		t.Fatalf("err = %v, events = %d, internal requests = %d; want the source in the own network fetched", err, len(evs), hits.Load())
	}
}

func TestSourceFailsOnRedirectToAnotherHost(t *testing.T) {
	t.Parallel()
	// Arrange
	var reached atomic.Bool
	var srv *httptest.Server
	srv = publisher(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/events.json" {
			http.Redirect(w, r, otherHost(srv)+"/elsewhere.json", http.StatusMovedPermanently)
			return
		}
		reached.Store(true)
	})

	// Act
	evs, err := newJSONSource(jsonCfg(srv.URL+"/events.json"), runAt(testClock)).Fetch(context.Background())

	// Assert
	var off *httpfetch.OffHostError
	if !errors.As(err, &off) || len(evs) != 0 || reached.Load() {
		t.Fatalf("err = %v, events = %d, target requested = %v; want the redirect refused", err, len(evs), reached.Load())
	}
	if want := otherHost(srv) + "/elsewhere.json"; off.Target != want || !strings.Contains(err.Error(), want) {
		t.Errorf("error %q doesn't name the target %s", err, want)
	}
}

func TestNextPathToAnotherHostIsNotRequested(t *testing.T) {
	// Arrange
	var reached atomic.Bool
	var srv *httptest.Server
	srv = publisher(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/events.json" {
			reached.Store(true)
			return
		}
		fmt.Fprintf(w, `{"next":%q,"events":[{"id":"1","title":"First page","start":"%s 10:00:00"}]}`,
			otherHost(srv)+"/page2.json", day(1))
	})
	logger, logged := captureLog()
	run := runAt(testClock)
	run.Log = logger

	// Act
	evs, err := newJSONSource(jsonCfg(srv.URL+"/events.json"), run).Fetch(context.Background())

	// Assert: the first page is kept, as for any later page that fails.
	if err != nil || len(evs) != 1 || reached.Load() {
		t.Fatalf("err = %v, events = %d, next page requested = %v; want only the first page", err, len(evs), reached.Load())
	}
	if !strings.Contains(logged.String(), otherHost(srv)+"/page2.json") {
		t.Errorf("log = %q, want a line that names the next page", logged.String())
	}
}

func TestCollectedLinkToAnotherHostIsNotRequested(t *testing.T) {
	// Arrange
	var reached atomic.Bool
	var srv *httptest.Server
	srv = publisher(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list" {
			reached.Store(true)
			return
		}
		fmt.Fprintf(w, `<html><body><a class="more" href="%s/detail">1</a></body></html>`, otherHost(srv))
	})
	cfg := stepConfig(t, `{
  "type": "html",
  "steps": [{
    "url": "`+srv.URL+`/list",
    "collect": { "links": { "selector": "a.more", "attr": "href" } }
  }],
  "url": "{item}",
  "forEach": { "var": "links" },`+widgetItemFields+`
}`)

	// Act
	evs, err := newStepSource(cfg, newTypedSource, runAt(testClock)).Fetch(context.Background())

	// Assert
	var off *httpfetch.OffHostError
	if !errors.As(err, &off) || off.Kind != "collected link" || len(evs) != 0 || reached.Load() {
		t.Fatalf("err = %v, events = %d, link requested = %v; want the collected link refused", err, len(evs), reached.Load())
	}
	if want := otherHost(srv) + "/detail"; off.Target != want {
		t.Errorf("target = %q, want %q", off.Target, want)
	}
}
