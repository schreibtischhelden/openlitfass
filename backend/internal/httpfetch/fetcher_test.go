package httpfetch

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"os"
	"testing"
	"unicode"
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

// captureLog collects the log output of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// The test servers of this package listen on loopback, which the dial
// guard refuses by default. Tests that are not about the guard run with
// the operator's opt-in.
func TestMain(m *testing.M) {
	SetAllowPrivateAddresses(true)
	os.Exit(m.Run())
}

// isLogBreaking reports the runes that must not reach the log unescaped.
func isLogBreaking(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}
