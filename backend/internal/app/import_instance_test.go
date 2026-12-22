package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/sources"
	"openlitfass/backend/internal/writer"
)

func TestImportedEventsTravelOneHop(t *testing.T) {
	// Arrange: the other instance publishes one event of its own and one it
	// took over from a third instance.
	inst, _ := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/data/events.json":
			fmt.Fprintf(w, `{"format":1,"events":[
			  {"id":"eigen-1","title":"Eigen","date":%[1]q,"startTime":"18:00","category":"Musik","price":{"free":true}},
			  {"id":"fremd-1","title":"Fremd","date":%[1]q,"startTime":"19:00","category":"Musik","price":{"free":true},"imported":true}
			]}`, future)
		case "/data/site.json":
			fmt.Fprint(w, `{"name":"Nachbar","timezone":"Europe/Berlin"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"type":"openlitfass","url":%q,"label":"Nachbar"}`, srv.URL)
	if err := os.WriteFile(filepath.Join(inst.SourcesDir(), "nachbar.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Musik","icon":["M0 0"]},{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	if _, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{AllowPrivateAddresses: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	// Assert
	var out writer.Output
	data, _ := os.ReadFile(inst.EventsOutput())
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Format != writer.Format {
		t.Errorf("format = %d, want %d", out.Format, writer.Format)
	}
	if len(out.Events) != 1 {
		t.Fatalf("want only the other instance's own event, got %+v", out.Events)
	}
	e := out.Events[0]
	if e.Title != "Eigen" || !e.Imported || e.SourceName != "nachbar" || e.URL != srv.URL+"/#eigen-1" {
		t.Errorf("imported event = %+v", e)
	}
	var infos writer.SourcesOutput
	data, _ = os.ReadFile(inst.Path("data", "sources.json"))
	if err := json.Unmarshal(data, &infos); err != nil {
		t.Fatal(err)
	}
	if infos.Sources[0].Name != "nachbar" || infos.Sources[0].Homepage != srv.URL {
		t.Errorf("sources.json should link the other instance: %+v", infos.Sources)
	}
}

func TestEventsFormatReadAndWrittenMatch(t *testing.T) {
	t.Parallel()
	if sources.EventsFormat != writer.Format {
		t.Fatalf("writer.Format = %d but sources.EventsFormat = %d: raise both together", writer.Format, sources.EventsFormat)
	}
}
