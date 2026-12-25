package server

import (
	"net/http"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
)

func TestRedirectTargetIsRelativeToTheRequest(t *testing.T) {
	rewrites := []site.Rewrite{{From: "de/"}, {From: "termine/", To: "events/"}}
	for path, want := range map[string]string{
		"/de":                   "./",
		"/de/":                  "../",
		"/de/embed.html":        "../embed.html",
		"/de/events/a.html":     "../../events/a.html",
		"/de//musterstadt.test": "../..//musterstadt.test",
		"/termine":              "events/",
		"/termine/":             "../events/",
		"/termine/a.html":       "../events/a.html",
		"/":                     "",
		"/den":                  "",
		"/en/termine/a.html":    "",
		"/kalender/alle.ics":    "",
		"/events/a.html":        "",
		"/data/termine/a.txt":   "",
	} {
		t.Run(path, func(t *testing.T) {
			// Act
			to, ok := redirectTarget(rewrites, path)

			// Assert
			if to != want || ok != (want != "") {
				t.Errorf("redirectTarget(%q) = %q, %v, want %q", path, to, ok, want)
			}
		})
	}
}

func TestServeAnswersTheLanguagesOfTheSite(t *testing.T) {
	// Arrange
	inst, webDir := scriptInstance(t)
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public"),
		Options: settings.SiteOptions{Embed: true, Language: "de", Languages: []string{"en"}}}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()

	t.Run("the prefixed default language is moved, query kept", func(t *testing.T) {
		// Act
		r := get(t, h, "/de/embed.html?kategorie=Musik")

		// Assert
		if r.StatusCode != http.StatusMovedPermanently || r.Header.Get("Location") != "../embed.html?kategorie=Musik" {
			t.Errorf("status %d, Location %q", r.StatusCode, r.Header.Get("Location"))
		}
	})
	t.Run("another start page is revalidated", func(t *testing.T) {
		r := get(t, h, "/en/")

		if r.StatusCode != http.StatusOK || r.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("status %d, Cache-Control %q", r.StatusCode, r.Header.Get("Cache-Control"))
		}
	})
	t.Run("another embed page may be framed", func(t *testing.T) {
		r := get(t, h, "/en/embed.html")

		if csp := r.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors *") || r.Header.Get("X-Frame-Options") != "" {
			t.Errorf("Content-Security-Policy %q, X-Frame-Options %q", csp, r.Header.Get("X-Frame-Options"))
		}
	})
}
