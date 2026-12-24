package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/writer"
)

// Inbox events, events of a source and events carried over from the previous
// run all end up with the fallback category if nothing gives them one.
func TestFetchAssignsFallbackCategory(t *testing.T) {
	t.Parallel()
	// Arrange: a source that fails, one that reports an event the failed
	// one had too (with a category), and inbox files.
	inst, _ := testInstance(t)
	if err := os.CopyFS(inst.InboxDir(), os.DirFS("testdata/fallback/inbox")); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed" {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`[{"title":"Both","start":"2099-01-06 10:00","category":"Kultur"}]`))
	}))
	defer srv.Close()
	writeJSONSource(t, inst, "broken", srv.URL+"/broken")
	if err := os.WriteFile(filepath.Join(inst.SourcesDir(), "feed.json"), []byte(`{"type":"json","url":"`+srv.URL+`/feed","mapping":{"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"},"category":{"path":"category"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	categoriesFile, err := os.ReadFile("testdata/fallback/categories.json")
	if err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile("testdata/fallback/previous-events.json")
	if err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string][]byte{inst.CategoryRegistry(): categoriesFile, inst.EventsOutput(): previous} {
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Act
	_, err = Fetch(t.Context(), httpfetch.New(), inst, settings.Fetch{AllowPrivateAddresses: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(inst.EventsOutput())
	if err != nil {
		t.Fatal(err)
	}
	var out writer.Output
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"No category": "Sonstiges", "Spaces": "Sonstiges", "Blank list": "Sonstiges",
		"Given": "Kultur", "Carried": "Sonstiges", "Both": "Kultur",
	}
	if len(out.Events) != len(want) {
		t.Fatalf("%d events, want %d:\n%s", len(out.Events), len(want), data)
	}
	for _, e := range out.Events {
		if e.Category != want[e.Title] {
			t.Errorf("%s: category = %q, want %q", e.Title, e.Category, want[e.Title])
		}
	}
}
