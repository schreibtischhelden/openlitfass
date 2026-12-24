package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/writer"
)

// A price such as "NaN" or 1e999 parses as a float that JSON cannot encode.
// It must cost the event its amount, never the run its events.json (#367).
type nonFiniteSource struct{ name, fixture, config string }

func TestFetchSurvivesNonFinitePrices(t *testing.T) {
	t.Parallel()
	const common = `"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}`
	all := []nonFiniteSource{
		{"json", "feed.json", `"type":"json","mapping":{` + common + `,"price":{"amountPath":"price"}}`},
		{"rss", "feed.rss", `"type":"rss","mapping":{"sourceId":{"path":"guid"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"},"price":{"amountPath":"price"}}`},
		{"html", "page.html", `"type":"html","itemSelector":"div.event","extract":{"title":{"selector":"h2"},"start":{"selector":"time"},"price":{"selector":".price"}},"mapping":{"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"},"price":{"amountPath":"price"}}`},
		{"regex", "regex.json", `"type":"json","mapping":{` + common + `,"price":{"amountPath":"text","amountRegex":"Eintritt: (\\S+) €"}}`},
	}
	// Each form on its own, then all of them in one run.
	for _, s := range all {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			fetchNonFinite(t, []nonFiniteSource{s})
		})
	}
	t.Run("all", func(t *testing.T) {
		t.Parallel()
		if n := len(fetchNonFinite(t, all)); n != 26 {
			t.Errorf("events = %d, want all 26", n)
		}
	})
}

// fetchNonFinite runs a whole fetch over sources whose events mix good and
// non-finite prices, checks the prices and returns the events written.
func fetchNonFinite(t *testing.T, list []nonFiniteSource) []model.Event {
	t.Helper()
	// Arrange
	inst, _ := testInstance(t)
	srv := httptest.NewServer(http.FileServer(http.Dir("testdata/nonfinite")))
	t.Cleanup(srv.Close)
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		cfg := fmt.Sprintf(`{"url":%q,%s}`, srv.URL+"/"+s.fixture, s.config)
		if err := os.WriteFile(filepath.Join(inst.SourcesDir(), s.name+".json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := Fetch(t.Context(), httpfetch.New(), inst, settings.Fetch{AllowPrivateAddresses: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) != 0 {
		t.Fatalf("failed sources: %v", res.Failed)
	}
	var out writer.Output
	data, err := os.ReadFile(inst.EventsOutput())
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	good := map[string]float64{"json good": 12.5, "rss 7": 7, "html 8": 8, "regex 9": 9}
	for _, e := range out.Events {
		p := e.Price
		if want, ok := good[e.Title]; ok {
			if p.Amount == nil || *p.Amount != want {
				t.Errorf("%s: price = %+v, want amount %v", e.Title, p, want)
			}
		} else if p.Free || p.Amount != nil {
			t.Errorf("%s: price = %+v, want unknown", e.Title, p)
		}
	}
	return out.Events
}
