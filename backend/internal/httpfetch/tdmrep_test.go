package httpfetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestTDMRepIsCachedPerOrigin(t *testing.T) {
	t.Parallel()
	// Arrange
	var hits int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/tdmrep.json" {
			mu.Lock()
			hits++
			mu.Unlock()
			w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	tr := newPoliteTransport(http.DefaultTransport)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	tr.tdmrep.now = func() time.Time { return now }

	// Act
	for _, p := range []string{"/a", "/b", "/c"} {
		if _, err := politeGetBody(context.Background(), tr, srv.URL+p); err != nil {
			t.Fatal(err)
		}
	}
	first := hits
	now = now.Add(robotsTTL + time.Minute)
	if _, err := politeGetBody(context.Background(), tr, srv.URL+"/d"); err != nil {
		t.Fatal(err)
	}

	// Assert
	if first != 1 || hits != 2 {
		t.Errorf("tdmrep.json fetched %d times for 3 requests, %d after expiry; want 1, 2", first, hits)
	}
}

func TestTDMRepServerErrorIsNoStatement(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/tdmrep.json" {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		w.Write([]byte("[]"))
	}))
	defer srv.Close()

	// Act
	_, err := politeGetBody(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

	// Assert: unlike robots.txt, a broken tdmrep.json reserves nothing.
	if err != nil {
		t.Fatalf("err = %v, want none", err)
	}
}

func TestTDMRepCheckedOnRedirectTarget(t *testing.T) {
	t.Parallel()
	// Arrange: /old is free but redirects into a reserved directory.
	var reached bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/tdmrep.json":
			w.Write([]byte(`[{"location":"/press/","tdm-reservation":1}]`))
		case "/old":
			http.Redirect(w, r, "/press/events", http.StatusFound)
		case "/press/events":
			reached = true
			w.Write([]byte("[]"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Act
	_, err := politeGetBody(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/old")

	// Assert: the target is requested (its header could still lift the
	// reservation), but its content is not used.
	if BlockReason(err) != BlockTDM || !reached {
		t.Errorf("err = %v, reached = %v; want a tdm block on the redirect target", err, reached)
	}
}

func TestParseTDMRepSkipsInvalidLocation(t *testing.T) {
	t.Parallel()
	body := []byte(`[
		{"location": "/%ff", "tdm-reservation": 1},
		{"location": "/a%c3", "tdm-reservation": 1},
		{"location": "/%zz*", "tdm-reservation": 1},
		{"location": "/keep", "tdm-reservation": 1}
	]`)
	rules := parseTDMRep(body)
	var matching int
	for _, r := range rules {
		if r.location.MatchString("/keep/x") {
			matching++
		}
		if r.location.MatchString("/other") {
			t.Errorf("rule %v must not match /other", r.location)
		}
	}
	if matching != 1 {
		t.Errorf("rule for /keep matched %d times, want 1 (rules: %d)", matching, len(rules))
	}
}

func FuzzParseTDMRep(f *testing.F) {
	f.Add([]byte(`[{"location":"/%ff","tdm-reservation":1}]`))
	f.Add([]byte(`[{"location":"/a/*$","tdm-reservation":true},{"location":"*","tdm-reservation":"0"}]`))
	f.Add([]byte(`not json`))
	f.Fuzz(func(_ *testing.T, body []byte) {
		for _, r := range parseTDMRep(body) {
			r.location.MatchString("/a/b?c=d")
		}
	})
}
