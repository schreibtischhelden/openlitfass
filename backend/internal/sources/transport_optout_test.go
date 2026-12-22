package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/mapping"
)

func TestHTMLSourceAndStepAreScrapedPages(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := optOutSite{header: hdr("X-Robots-Tag", "noindex"), contentType: "text/html", body: htmlPage("")}.start(t)
	run := runAt(liveClock)
	src := NewHTMLSource(config.SourceConfig{Name: "page", URL: srv.URL + "/events", ItemSelector: "p"}, run)
	step := config.Step{URL: srv.URL + "/list", Collect: map[string]config.CollectRule{"ids": {Selector: "p"}}}

	// Act
	_, srcErr := src.Fetch(context.Background())
	stepErr := runStep(context.Background(), run.Client, step, map[string][]string{})

	// Assert
	if httpfetch.BlockReason(srcErr) != httpfetch.BlockNoindex || httpfetch.BlockReason(stepErr) != httpfetch.BlockNoindex {
		t.Errorf("source err = %v, step err = %v; want both blocked by noindex", srcErr, stepErr)
	}
}

func TestAuthStatusBlocksWithoutOverride(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			// Arrange: every override is set; none applies to auth.
			srv := optOutSite{status: status}.start(t)
			src := withIgnoreRobots(withIgnoreTdm(withIgnoreNoindex(
				NewJSONSource(config.SourceConfig{Name: "members", URL: srv.URL + "/events", Mapping: &mapping.SourceMapping{}}, runAt(liveClock)))))

			// Act
			_, err := src.Fetch(context.Background())

			// Assert
			var blocked *httpfetch.BlockedError
			if !errors.As(err, &blocked) || blocked.Reason != httpfetch.BlockAuth {
				t.Fatalf("err = %v, want an auth BlockedError", err)
			}
			if !strings.Contains(blocked.Detail, http.StatusText(status)) {
				t.Errorf("detail %q doesn't name the status", blocked.Detail)
			}
		})
	}
}

func TestIgnoreTdmSkipsTheCheck(t *testing.T) {
	t.Parallel()
	// Arrange
	var fileRequested bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/tdmrep.json":
			fileRequested = true
			w.Write([]byte(`[{"location":"/","tdm-reservation":1}]`))
		case "/events":
			w.Header().Set("tdm-reservation", "1")
			w.Write([]byte("[]"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	src := withIgnoreTdm(NewJSONSource(config.SourceConfig{Name: "allowed", URL: srv.URL + "/events", Mapping: &mapping.SourceMapping{}}, runAt(liveClock)))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if fileRequested {
		t.Error("tdmrep.json requested despite ignoreTdm")
	}
}

func TestIgnoreNoindexSkipsTheCheck(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := optOutSite{header: hdr("X-Robots-Tag", "noindex", "X-Robots-Tag", "openlitfass: noarchive"), contentType: "text/html",
		body: htmlPage(`<meta name="robots" content="noarchive"><meta name="openlitfass" content="noindex">`)}.start(t)
	src := withIgnoreNoindex(NewHTMLSource(config.SourceConfig{Name: "allowed", URL: srv.URL + "/events", ItemSelector: "p"}, runAt(liveClock)))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("err = %v, want none", err)
	}
}

func TestIgnoreTdmDoesNotSkipNoindex(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := optOutSite{header: hdr("tdm-reservation", "1", "X-Robots-Tag", "openlitfass: noindex")}.start(t)
	src := withIgnoreTdm(NewJSONSource(config.SourceConfig{Name: "half", URL: srv.URL + "/events", Mapping: &mapping.SourceMapping{}}, runAt(liveClock)))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if httpfetch.BlockReason(err) != httpfetch.BlockNoindex {
		t.Fatalf("err = %v, want reason %q", err, httpfetch.BlockNoindex)
	}
}

func TestIgnoreRobotsSkipsTheCheck(t *testing.T) {
	t.Parallel()
	// Arrange
	rec := newUARecorder(t, "User-agent: *\nDisallow: /\n")
	src := withIgnoreRobots(NewJSONSource(config.SourceConfig{Name: "allowed", URL: rec.URL + "/events", Mapping: &mapping.SourceMapping{}}, runAt(liveClock)))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !rec.hit("/events") || rec.hit("/robots.txt") {
		t.Errorf("events requested = %v, robots.txt requested = %v; want true, false", rec.hit("/events"), rec.hit("/robots.txt"))
	}
}
