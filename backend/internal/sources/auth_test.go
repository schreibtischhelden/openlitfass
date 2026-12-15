package sources

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

const (
	testUser     = "veranstalter"
	testPassword = "s3cr:et-pa55"
	testToken    = "tok3n.ABC-def_~+/="
)

var wantBasic = "Basic " + base64.StdEncoding.EncodeToString([]byte(testUser+":"+testPassword))

func TestParseCredentials(t *testing.T) {
	tests := []struct {
		name, value, want, wantErr string
	}{
		{"basic", "basic:" + testUser + ":" + testPassword, wantBasic, ""},
		{"basic scheme case-insensitive", "Basic:" + testUser + ":" + testPassword, wantBasic, ""},
		{"basic empty password", "basic:" + testUser + ":", "Basic " + base64.StdEncoding.EncodeToString([]byte(testUser+":")), ""},
		{"trailing line break dropped", "basic:" + testUser + ":" + testPassword + "\r\n", wantBasic, ""},
		{"bearer", "bearer:" + testToken, "Bearer " + testToken, ""},
		{"bearer scheme case-insensitive", "BEARER:" + testToken, "Bearer " + testToken, ""},
		{"no scheme", testUser, "", "no scheme"},
		{"plain user:password", testUser + ":" + testPassword, "", "unknown scheme"},
		{"basic without password", "basic:" + testUser, "", "basic needs"},
		{"basic without user", "basic::" + testPassword, "", "basic needs"},
		{"basic with control character", "basic:" + testUser + ":pa\x00ss", "", "control character"},
		{"bearer empty", "bearer:", "", "bearer needs"},
		{"bearer with space", "bearer:" + testToken + " x", "", "bearer needs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got, err := parseCredentials(tt.value)

			// Assert
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want one containing %q", err, tt.wantErr)
				}
				for _, secret := range []string{testUser, testPassword, testToken} {
					if strings.Contains(err.Error(), secret) {
						t.Errorf("error %q quotes the value", err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("parseCredentials = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCredentialsSendsTo(t *testing.T) {
	c := &credentials{host: "events.example.org", port: "443"}
	tests := []struct {
		url  string
		want bool
	}{
		{"https://events.example.org/feed", true},
		{"https://EVENTS.example.org./feed", true},
		{"https://events.example.org:443/feed", true},
		{"http://events.example.org/feed", false},
		{"https://events.example.org:8443/feed", false},
		{"https://www.events.example.org/feed", false},
		{"https://example.org/feed", false},
		{"https://other.example/feed", false},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			// Arrange
			u, err := url.Parse(tt.url)
			if err != nil {
				t.Fatal(err)
			}

			// Act
			got := c.sendsTo(u)

			// Assert
			if got != tt.want {
				t.Errorf("sendsTo(%s) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

// authRecorder is an https site that notes the Authorization header of
// every request by path and answers through handle.
type authRecorder struct {
	*httptest.Server
	mu     sync.Mutex
	got    map[string][]string
	handle func(w http.ResponseWriter, r *http.Request)
}

func newAuthRecorder(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *authRecorder {
	t.Helper()
	rec := &authRecorder{got: map[string][]string{}, handle: handle}
	rec.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.mu.Lock()
		rec.got[r.URL.Path] = append(rec.got[r.URL.Path], r.Header.Get("Authorization"))
		rec.mu.Unlock()
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		rec.handle(w, r)
	}))
	t.Cleanup(rec.Close)
	return rec
}

func (r *authRecorder) authorizations(path string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.got[path]...)
}

// credentialsFor binds Basic test credentials to srv, as withAuth would
// for a source whose url is on srv.
func credentialsFor(t *testing.T, srv *httptest.Server) *credentials {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &credentials{env: "OL_AUTH_TEST", authorization: wantBasic, host: canonicalHost(u.Hostname()), port: effectivePort(u)}
}

// tlsClient is httpClient with its own politeTransport, trusting the test
// server's certificate.
func tlsClient(srv *httptest.Server) *http.Client {
	return &http.Client{Transport: withHTTPCache(newPoliteTransport(srv.Client().Transport)), CheckRedirect: checkRedirect}
}

func getWith(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

func TestCredentialsSentOnlyToTheSourcesRequests(t *testing.T) {
	// Arrange
	srv := newAuthRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/feed", http.StatusFound)
			return
		}
		fmt.Fprint(w, "ok")
	})
	ctx := withCredentials(context.Background(), credentialsFor(t, srv.Server))

	// Act
	_, err := getWith(ctx, tlsClient(srv.Server), srv.URL+"/start")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/start", "/feed"} {
		if got := srv.authorizations(path); len(got) != 1 || got[0] != wantBasic {
			t.Errorf("Authorization on %s = %q, want %q", path, got, wantBasic)
		}
	}
	for _, path := range []string{"/robots.txt", "/.well-known/tdmrep.json"} {
		for _, got := range srv.authorizations(path) {
			if got != "" {
				t.Errorf("%s got Authorization %q, want none", path, got)
			}
		}
	}
}

func TestCredentialsDroppedOnRedirectToAnotherHost(t *testing.T) {
	// Arrange: same host name, another port - checkRedirect follows it,
	// the credentials stay behind.
	other := newAuthRecorder(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") })
	srv := newAuthRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/feed", http.StatusFound)
	})
	ctx := withCredentials(context.Background(), credentialsFor(t, srv.Server))
	client := tlsClient(srv.Server)

	// Act
	_, err := getWith(ctx, client, srv.URL+"/start")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got := srv.authorizations("/start"); len(got) != 1 || got[0] != wantBasic {
		t.Errorf("Authorization on the source's host = %q, want %q", got, wantBasic)
	}
	if got := other.authorizations("/feed"); len(got) != 1 || got[0] != "" {
		t.Errorf("Authorization after the redirect = %q, want none", got)
	}
}

func TestCredentialsNeverOverHTTP(t *testing.T) {
	// Arrange: credentials bound to the host and port of a plain http
	// server (the config refuses such a source; this checks the transport).
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/feed" {
			got = append(got, r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, "ok")
	}))
	t.Cleanup(srv.Close)
	ctx := withCredentials(context.Background(), credentialsFor(t, srv))

	// Act
	_, err := getWith(ctx, &http.Client{Transport: newPoliteTransport(http.DefaultTransport)}, srv.URL+"/feed")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "" {
		t.Errorf("Authorization over http = %q, want none", got)
	}
}

func TestCredentialedRequestsAreNotCached(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	useCache(t, dir)
	srv := newAuthRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, "restricted")
	})
	ctx := withCredentials(context.Background(), credentialsFor(t, srv.Server))
	client := tlsClient(srv.Server)

	// Act
	for range 2 {
		if body, err := getWith(ctx, client, srv.URL+"/feed"); err != nil || body != "restricted" {
			t.Fatalf("body, err = %q, %v", body, err)
		}
	}

	// Assert
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache holds %v, want nothing from a request with credentials", files)
	}
	if got := srv.authorizations("/feed"); len(got) != 2 || got[0] != wantBasic || got[1] != wantBasic {
		t.Errorf("Authorization = %q, want it on both requests", got)
	}
}

func TestRejectedCredentialsAreAFailureNotABlock(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		sameURL bool
		want    string
	}{
		{"401", http.StatusUnauthorized, true, "credentials rejected (from OL_AUTH_TEST)"},
		{"403", http.StatusForbidden, true, "credentials rejected (from OL_AUTH_TEST)"},
		{"401 on another port", http.StatusUnauthorized, false, "are only sent to https://"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			other := newAuthRecorder(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tt.status) })
			srv := newAuthRecorder(t, func(w http.ResponseWriter, r *http.Request) {
				if !tt.sameURL {
					http.Redirect(w, r, other.URL+"/feed", http.StatusFound)
					return
				}
				w.WriteHeader(tt.status)
			})
			ctx := withCredentials(context.Background(), credentialsFor(t, srv.Server))

			// Act
			_, err := getWith(ctx, tlsClient(srv.Server), srv.URL+"/feed")

			// Assert
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want one containing %q", err, tt.want)
			}
			if reason := BlockReason(err); reason != "" {
				t.Errorf("BlockReason = %q, want none: a source with credentials fails", reason)
			}
			if strings.Contains(err.Error(), testPassword) || strings.Contains(err.Error(), wantBasic) {
				t.Errorf("error %q contains the credentials", err)
			}
		})
	}
}

type countingSource struct{ calls int }

func (s *countingSource) Name() string { return "counting" }

func (s *countingSource) Fetch(ctx context.Context) ([]model.Event, error) {
	s.calls++
	if credentialsFrom(ctx) == nil {
		return nil, errors.New("no credentials in the context")
	}
	return nil, nil
}

func TestAuthSourceVariable(t *testing.T) {
	tests := []struct {
		name, value, wantErr string
		wantCalls            int
	}{
		{"set", "bearer:" + testToken, "", 1},
		{"unset", "", "environment variable OL_AUTH_TEST is not set or empty", 0},
		{"malformed", testUser + ":" + testPassword, "credentials in OL_AUTH_TEST: unknown scheme", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			inner := &countingSource{}
			src := withAuth(inner, config.SourceConfig{URL: "https://events.example.org/feed", AuthEnv: "OL_AUTH_TEST"})
			src.(*authSource).getenv = func(name string) string {
				if name != "OL_AUTH_TEST" {
					t.Errorf("read variable %s", name)
				}
				return tt.value
			}

			// Act
			_, err := src.Fetch(context.Background())

			// Assert
			if tt.wantErr == "" && err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want one containing %q", err, tt.wantErr)
			}
			if inner.calls != tt.wantCalls {
				t.Errorf("inner fetched %d times, want %d: never without the credentials", inner.calls, tt.wantCalls)
			}
		})
	}
}

// useTLSPublisher lets httpClient, the client of every source, trust srv's
// certificate for the rest of the test.
func useTLSPublisher(t *testing.T, srv *httptest.Server) {
	t.Helper()
	prevBase, prevRobots := polite.base, polite.robots.client.Transport
	polite.base = cachingTransport{base: srv.Client().Transport}
	polite.robots.client.Transport = userAgentTransport{srv.Client().Transport}
	t.Cleanup(func() {
		polite.base, polite.robots.client.Transport = prevBase, prevRobots
	})
}

func TestSourceWithAuthEnvEndToEnd(t *testing.T) {
	tests := []struct {
		name, value string
		wantEvents  int
		wantErr     string
	}{
		{"granted", "basic:" + testUser + ":" + testPassword, 1, ""},
		{"rejected", "basic:" + testUser + ":wrong-" + testPassword, 0, "credentials rejected"},
		{"variable missing", "", 0, "is not set or empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			hits := 0
			srv := newAuthRecorder(t, func(w http.ResponseWriter, r *http.Request) {
				hits++
				if r.Header.Get("Authorization") != wantBasic {
					w.Header().Set("WWW-Authenticate", `Basic realm="events"`)
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				fmt.Fprintf(w, `{"events":[{"id":"1","title":"Konzert","start":"%s 20:00:00"}]}`, day(1))
			})
			useTLSPublisher(t, srv.Server)
			dir := t.TempDir()
			file := filepath.Join(dir, "veranstalter.json")
			source := fmt.Sprintf(`{"type":"json","url":%q,"authEnv":"OL_AUTH_TEST","permission":"granted by the publisher",
				"itemsPath":"events","mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04:05"}}}`,
				srv.URL+"/feed")
			if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("OL_AUTH_TEST", tt.value)
			logs := captureLog(t)

			// Act
			all := All(dir, filepath.Join(dir, "no-inbox"), "")
			events, err := all[0].Fetch(context.Background())

			// Assert
			if tt.wantErr == "" && err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want one containing %q", err, tt.wantErr)
			}
			if len(events) != tt.wantEvents {
				t.Errorf("got %d events, want %d", len(events), tt.wantEvents)
			}
			if tt.value == "" && hits != 0 {
				t.Errorf("source fetched %d times without its credentials, want 0", hits)
			}
			status, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for what, text := range map[string]string{"source status": string(status), "log": logs.String()} {
				for _, secret := range []string{testPassword, wantBasic, strings.TrimPrefix(wantBasic, "Basic ")} {
					if strings.Contains(text, secret) {
						t.Errorf("%s contains the credentials: %s", what, text)
					}
				}
			}
			if !strings.Contains(string(status), `"authEnv": "OL_AUTH_TEST"`) {
				t.Errorf("source file lost its authEnv: %s", status)
			}
		})
	}
}
