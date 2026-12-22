package httpfetch

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"unicode"

	"openlitfass/backend/internal/logging"
)

// get makes a GET request through a fresh politeTransport.
func politeGet(ctx context.Context, tr *politeTransport, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// captureLog makes tr log into the returned buffer, in the text format.
func captureLog(tr *politeTransport) *bytes.Buffer {
	var buf bytes.Buffer
	tr.log = logging.New(&buf, logging.FormatText, logging.LevelDebug)
	return &buf
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// isLogBreaking reports the runes that must not reach the log unescaped.
func isLogBreaking(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// clientGet makes a GET request with client and returns the body.
func clientGet(t *testing.T, client *Client, url string) (string, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

func TestClientSendsItsUserAgent(t *testing.T) {
	t.Parallel()
	// Arrange
	rec := newUARecorder(t, "User-agent: *\nAllow: /\n")
	client := New(WithPrivateAddresses(true), WithUserAgent("v1.2.3", "https://instance.example"))
	want := "openLitfass/1.2.3 (+https://openlitfass.org; +https://instance.example)"

	// Act
	_, err := clientGet(t, client, rec.URL+"/events")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/robots.txt", "/events"} {
		if got, _ := rec.userAgent(path); got != want {
			t.Errorf("User-Agent of %s = %q, want %q", path, got, want)
		}
	}
	if got := client.UserAgent(); got != want {
		t.Errorf("UserAgent() = %q, want %q", got, want)
	}
}

func TestClientsDoNotShareConfiguration(t *testing.T) {
	t.Parallel()
	// Arrange
	rec := newUARecorder(t, "")
	first := New(WithPrivateAddresses(true), WithUserAgent("1.0.0", ""))
	second := New(WithPrivateAddresses(true), WithUserAgent("2.0.0", ""))

	// Act
	_, err1 := clientGet(t, first, rec.URL+"/first")
	_, err2 := clientGet(t, second, rec.URL+"/second")

	// Assert
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if got, _ := rec.userAgent("/first"); !strings.HasPrefix(got, "openLitfass/1.0.0 ") {
		t.Errorf("first client sent %q", got)
	}
	if got, _ := rec.userAgent("/second"); !strings.HasPrefix(got, "openLitfass/2.0.0 ") {
		t.Errorf("second client sent %q", got)
	}
}

func TestClientUsesItsHTTPCache(t *testing.T) {
	t.Parallel()
	// Arrange
	site := newVersionedSite(t, "events", `"v1"`)
	dir := t.TempDir()
	cache := useCache(t, dir)
	client := New(WithPrivateAddresses(true), WithHTTPCache(cache))

	// Act
	_, err := clientGet(t, client, site.URL+"/events")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if files := entryFiles(t, dir); len(files) != 1 {
		t.Errorf("cache entries = %v, want one", files)
	}
}

func TestForRunKeepsTheRateLimitsOfTheHosts(t *testing.T) {
	t.Parallel()
	// Arrange: a host asks for two minutes of rest
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		requests.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	client := New(WithPrivateAddresses(true))
	if _, err := clientGet(t, client, srv.URL+"/events"); BlockReason(err) != BlockRateLimit {
		t.Fatalf("setup: err = %v, want rate-limit", err)
	}

	// Act
	next := client.ForRun(WithPrivateAddresses(true))
	_, errNext := clientGet(t, next, srv.URL+"/events")
	_, errFresh := clientGet(t, New(WithPrivateAddresses(true)), srv.URL+"/events")

	// Assert
	if BlockReason(errNext) != BlockRateLimit {
		t.Errorf("next run: err = %v, want the host still rate-limited", errNext)
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("requests = %d, want 2: none in the next run, one by the fresh client (err %v)", got, errFresh)
	}
}
