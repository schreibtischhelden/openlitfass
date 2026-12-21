package sources

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/mapping"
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

func TestBlockedSourceReportsTheReason(t *testing.T) {
	// Arrange
	rec := newUARecorder(t, "User-agent: openLitfass\nDisallow: /\n")
	src := NewJSONSource(config.SourceConfig{Name: "closed", URL: rec.URL + "/events", Mapping: &mapping.SourceMapping{}})

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if BlockReason(err) != BlockRobots {
		t.Fatalf("err = %v, want reason %q", err, BlockRobots)
	}
	if rec.hit("/events") {
		t.Error("blocked request reached the server")
	}
}
