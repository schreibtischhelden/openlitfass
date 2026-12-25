package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBasePath(t *testing.T) {
	tests := map[string]string{
		"":                                     "/",
		"https://musterstadt.test":             "/",
		"https://musterstadt.test/":            "/",
		"https://musterstadt.test/calendar":    "/calendar/",
		"https://musterstadt.test/a/calendar/": "/a/calendar/",
		"://broken":                            "/",
	}
	for baseURL, want := range tests {
		if got := basePath(baseURL); got != want {
			t.Errorf("basePath(%q) = %q, want %q", baseURL, got, want)
		}
	}
}

func TestUnderBasePath(t *testing.T) {
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.URL.Path) })
	h := underBasePath("/a/calendar/", echo)
	tests := []struct {
		name, target, body, location string
	}{
		{"proxy that keeps the path", "/a/calendar/data/events.json", "/data/events.json", ""},
		{"start page", "/a/calendar/", "/", ""},
		{"proxy that strips the path", "/data/events.json", "/data/events.json", ""},
		{"path without slash", "/a/calendar?x=1", "", "calendar/?x=1"},
		{"address that only begins alike", "/a/calendars", "/a/calendars", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()

			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.target, nil))

			if got := w.Header().Get("Location"); got != tt.location {
				t.Errorf("Location = %q, want %q", got, tt.location)
			}
			if got := w.Body.String(); got != tt.body {
				t.Errorf("served %q, want %q", got, tt.body)
			}
		})
	}
}
