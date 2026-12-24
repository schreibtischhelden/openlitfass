package update

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openlitfass/backend/internal/logging"
)

// logRecorder collects the lines an updateChecker logs, in the text format.
type logRecorder struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logRecorder) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logRecorder) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func releaseServer(t *testing.T, status int, body string) (*httptest.Server, *atomic.Value) {
	t.Helper()
	var ua atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua.Store(r.Header.Get("User-Agent"))
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &ua
}

func testChecker(t *testing.T, url, running string, rec *logRecorder) *updateChecker {
	t.Helper()
	tr := &http.Transport{} // not shared with parallel tests
	t.Cleanup(tr.CloseIdleConnections)
	return &updateChecker{client: &http.Client{Timeout: 5 * time.Second, Transport: tr}, latestURL: url, version: running, log: logging.New(rec, logging.FormatText, logging.LevelDebug)}
}

func TestUpdateCheckWarnsAboutNewerRelease(t *testing.T) {
	// Arrange
	srv, ua := releaseServer(t, http.StatusOK, `{"tag_name":"v0.11.0","name":"x"}`)
	rec := &logRecorder{}
	c := testChecker(t, srv.URL, "0.10.0", rec)

	// Act
	err := c.check(t.Context())

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	want := `level=WARN msg="newer openLitfass release available" latest=0.11.0 running=0.10.0 url=` + releaseTagURL + "v0.11.0\n"
	if got := rec.all(); !strings.HasSuffix(got, want) || strings.Count(got, "\n") != 1 {
		t.Errorf("log = %q, want %q", got, want)
	}
	if got := ua.Load(); got != "openLitfass/0.10.0 (+https://openlitfass.org)" {
		t.Errorf("User-Agent = %q, want the project one without instance", got)
	}
}

func TestUpdateCheckIsQuietWhenCurrent(t *testing.T) {
	for _, tag := range []string{"v0.10.0", "v0.9.3", "v0.10.0-rc.1"} {
		// Arrange
		srv, _ := releaseServer(t, http.StatusOK, `{"tag_name":"`+tag+`"}`)
		rec := &logRecorder{}
		c := testChecker(t, srv.URL, "0.10.0", rec)

		// Act
		err := c.check(t.Context())

		// Assert
		if err != nil || rec.all() != "" {
			t.Errorf("latest %s: err %v, log %q; want silence", tag, err, rec.all())
		}
	}
}

func TestUpdateCheckFailuresOnlyLog(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
	}{
		"server error": {http.StatusInternalServerError, ""},
		"rate limited": {http.StatusForbidden, `{"message":"API rate limit exceeded"}`},
		"broken JSON":  {http.StatusOK, `{"tag_name":`},
		"no version":   {http.StatusOK, `{"tag_name":"nightly\nfake log line"}`},
	}
	for name, tc := range cases {
		// Arrange
		srv, _ := releaseServer(t, tc.status, tc.body)
		rec := &logRecorder{}
		c := testChecker(t, srv.URL, "0.10.0", rec)

		// Act
		c.run(t.Context())

		// Assert
		got := rec.all()
		if !strings.Contains(got, `level=WARN msg="update check failed" err=`) || strings.Count(got, "\n") != 1 {
			t.Errorf("%s: log = %q, want one failure line", name, got)
		}
	}
}

func TestUpdateCheckSkipsDevBuilds(t *testing.T) {
	// Arrange
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	rec := &logRecorder{}
	c := testChecker(t, srv.URL, "dev", rec)

	// Act
	err := c.check(t.Context())

	// Assert
	if err != nil || hits.Load() != 0 {
		t.Errorf("dev build: err %v, %d requests; want none", err, hits.Load())
	}
}

func TestRunUpdateChecksRepeatsUntilCancelled(t *testing.T) {
	// Arrange
	var hits atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 3 {
			cancel()
		}
		_, _ = w.Write([]byte(`{"tag_name":"v0.10.0"}`))
	}))
	defer srv.Close()
	c := testChecker(t, srv.URL, "0.10.0", &logRecorder{})
	done := make(chan struct{})

	// Act
	go func() {
		runUpdateChecks(ctx, c, time.Millisecond, time.Millisecond)
		close(done)
	}()

	// Assert
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runUpdateChecks did not stop after cancel")
	}
	if n := hits.Load(); n != 3 {
		t.Errorf("%d checks, want 3", n)
	}
}

func TestParseVersion(t *testing.T) {
	cases := map[string]string{
		"0.10.0":         "0.10.0",
		"v1.2.3":         "1.2.3",
		"1.2.3-rc.1":     "1.2.3-rc.1",
		"1.2.3+build.5":  "1.2.3",
		"dev":            "",
		"main":           "",
		"sha-1a2b3c4":    "",
		"1.2":            "",
		"01.2.3":         "",
		"1.2.3-rc 1":     "",
		"1.2.3-\nforged": "",
	}
	for in, want := range cases {
		// Act
		v, ok := parseVersion(in)

		// Assert
		got := ""
		if ok {
			got = v.String()
		}
		if got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVersionLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.9.0", "0.10.0", true},
		{"0.10.0", "0.9.0", false},
		{"0.10.0", "0.10.1", true},
		{"0.10.0", "1.0.0", true},
		{"0.10.0-rc.1", "0.10.0", true},
		{"0.10.0", "0.10.0-rc.1", false},
		{"0.10.0-rc.1", "0.10.0-rc.2", true},
		{"0.10.0", "0.10.0", false},
	}
	for _, tc := range cases {
		// Arrange
		a, _ := parseVersion(tc.a)
		b, _ := parseVersion(tc.b)

		// Act
		got := a.less(b)

		// Assert
		if got != tc.want {
			t.Errorf("%s < %s = %t, want %t", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestRunLogsStackOfPanickingClient(t *testing.T) {
	// Arrange
	rec := &logRecorder{}
	c := testChecker(t, "http://example.invalid", "0.10.0", rec)
	c.client = &http.Client{Transport: panicTransport{}}

	// Act
	c.run(t.Context())

	// Assert
	got := rec.all()
	if !strings.Contains(got, `level=ERROR msg="update check panicked" panic=kaputt stack=`) || !strings.Contains(got, "goroutine") {
		t.Errorf("log = %q, want the error line and a stack", got)
	}
}

type panicTransport struct{}

func (panicTransport) RoundTrip(*http.Request) (*http.Response, error) { panic("kaputt") }
