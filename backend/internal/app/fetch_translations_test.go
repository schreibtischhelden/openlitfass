package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/writer"
)

// translatedInstance has a source with an English page, which answers with the
// returned status.
func translatedInstance(t *testing.T) (instance.Instance, *atomic.Int64) {
	t.Helper()
	inst, _ := testInstance(t)
	var status atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/de":
			_, _ = w.Write([]byte(`[{"id":"1","title":"Lesung","start":"2099-01-06 19:00"}]`))
		case "/en":
			w.WriteHeader(int(status.Load()))
			_, _ = w.Write([]byte(`[{"id":"1","title":"Reading","start":"2099-01-06 19:00"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	writeJSONSource(t, inst, "venue", srv.URL+"/de")
	file := filepath.Join(inst.SourcesDir(), "venue.json")
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	withEnglish := strings.Replace(string(source), "{", `{"translations":{"en":{"url":"`+srv.URL+`/en"}},`, 1)
	if err := os.WriteFile(file, []byte(withEnglish), 0o600); err != nil {
		t.Fatal(err)
	}
	return inst, &status
}

// A language that fails leaves the source and its earlier translations alone;
// a language whose page is closed to robots loses them.
func TestFetchKeepsTranslationsWhenALanguageFails(t *testing.T) {
	t.Parallel()
	// Arrange
	inst, status := translatedInstance(t)
	client := httpfetch.New()

	for _, step := range []struct {
		name      string
		status    int64
		languages []string
		want      string // title in English
		wantError bool   // in the status of the source
	}{
		{"fetched", http.StatusOK, []string{"en"}, "Reading", false},
		{"failed", http.StatusInternalServerError, []string{"en"}, "Reading", true},
		{"closed to robots", http.StatusForbidden, []string{"en"}, "", true},
		{"back", http.StatusOK, []string{"en"}, "Reading", false},
		{"no longer offered", http.StatusOK, nil, "", false},
	} {
		// Act
		status.Store(step.status)
		res, err := Fetch(t.Context(), client, inst, settings.Fetch{AllowPrivateAddresses: true, Languages: step.languages}, fixedNow, nil)

		// Assert
		if err != nil || res.Events != 1 || len(res.Failed) != 0 {
			t.Fatalf("%s: %d events, failed %v, %v", step.name, res.Events, res.Failed, err)
		}
		events, err := writer.LoadPrevious(inst.EventsOutput())
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.LoadTranslations(inst.DataDir(), events, []string{"en"}); err != nil {
			t.Fatal(err)
		}
		if got := events[0].Translations["en"].Title; got != step.want {
			t.Errorf("%s: English title %q, want %q", step.name, got, step.want)
		}
		configs, err := config.Load(inst.SourcesDir())
		if err != nil {
			t.Fatal(err)
		}
		if st := configs[0].Status; (st.TranslationErrors["en"] != "") != step.wantError || st.LastError != "" {
			t.Errorf("%s: status %+v", step.name, st)
		}
	}
}
