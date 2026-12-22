package sources

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/model"
)

const (
	testUser     = "veranstalter"
	testPassword = "s3cr:et-pa55"
	testToken    = "tok3n.ABC-def_~+/="
)

var wantBasic = "Basic " + base64.StdEncoding.EncodeToString([]byte(testUser+":"+testPassword))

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

type countingSource struct{ calls int }

func (s *countingSource) Name() string { return "counting" }

func (s *countingSource) Fetch(ctx context.Context) ([]model.Event, error) {
	s.calls++
	if httpfetch.CredentialsFrom(ctx) == nil {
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

// useTLSPublisher lets httpfetch.Client, the client of every source, trust
// srv's certificate for the rest of the test.
func useTLSPublisher(t *testing.T, srv *httptest.Server) {
	t.Helper()
	httpfetch.UseBaseTransportForTest(t, srv.Client().Transport)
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
			all := All(dir, filepath.Join(dir, "no-inbox"), "", testClock)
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
