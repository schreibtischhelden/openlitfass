package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
)

func TestKeepInArea(t *testing.T) {
	t.Parallel()
	// Arrange: a 2 km circle; events with own coordinates inside and
	// outside, one placed by its place reference, one by the place's match
	// terms, one at a place without coordinates and one nowhere.
	area := &config.Area{Lat: 52.55, Lng: 13.47, RadiusKm: 2}
	pl := &places.File{Places: []places.Place{
		{ID: "bib", Name: "Bibliothek", Lat: 52.553, Lon: 13.462, Refs: []string{"vow:1"}},
		{ID: "fern", Name: "Fernsehturm", Lat: 52.5208, Lon: 13.4094},
		{ID: "ohne", Name: "Hinterhof"},
	}}
	events := []model.Event{
		{Title: "inside", Location: model.Location{Name: "Irgendwo", Lat: ptr(52.556), Lng: ptr(13.46)}},
		{Title: "outside", Location: model.Location{Name: "Bibliothek", Lat: ptr(52.40), Lng: ptr(13.05)}},
		{Title: "by reference", Place: "vow:1", Location: model.Location{Name: "Saal 2"}},
		{Title: "by match", Location: model.Location{Name: "Lesung in der Bibliothek"}},
		{Title: "far place", Location: model.Location{Name: "Fernsehturm"}},
		{Title: "place without coordinates", Location: model.Location{Name: "Hinterhof"}},
		{Title: "nowhere", Location: model.Location{Name: "Unbekannt"}},
	}

	// Act
	got := keepInArea("nachbar", events, area, &locator{places: pl}, nil)

	// Assert
	want := []string{"inside", "by reference", "by match"}
	if len(got) != len(want) {
		t.Fatalf("kept %d events, want %v: %+v", len(got), want, got)
	}
	for i, w := range want {
		if got[i].Title != w {
			t.Errorf("kept[%d] = %q, want %q", i, got[i].Title, w)
		}
	}
	if len(events) != 7 || events[1].Title != "outside" {
		t.Error("the input slice must not be changed")
	}
}

func TestKeepInAreaWithoutPlaces(t *testing.T) {
	t.Parallel()
	area := &config.Area{Lat: 52.55, Lng: 13.47, RadiusKm: 2}
	events := []model.Event{
		{Title: "inside", Location: model.Location{Lat: ptr(52.551), Lng: ptr(13.471)}},
		{Title: "unlocated", Location: model.Location{Name: "Bibliothek"}},
	}
	got := keepInArea("s", events, area, &locator{}, nil)
	if len(got) != 1 || got[0].Title != "inside" {
		t.Errorf("got %+v", got)
	}
	if out := keepInArea("s", events, nil, &locator{}, nil); len(out) != 2 {
		t.Error("without an area every event stays")
	}
}

func TestSourceAreasAndPlaces(t *testing.T) {
	t.Parallel()
	// Arrange
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "sources")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(srcDir, "nah.json"), `{"type":"ical","url":"https://a.example/x.ics","area":{"lat":52.55,"lng":13.47,"radiusKm":2}}`)
	write(filepath.Join(srcDir, "alle.json"), `{"type":"ical","url":"https://b.example/x.ics"}`)
	write(filepath.Join(dir, places.FileName), `{"types":[{"name":"Ort","icon":["x"]}],"places":[{"id":"bib","name":"Bibliothek","type":"Ort","lat":52.553,"lon":13.462}]}`)
	inst := instance.Instance{Dir: dir}

	// Act
	loaded, _ := config.LoadDir(inst.SourcesDir())
	areas := sourceAreas(loaded.Configs)
	f := &fetchRun{inst: inst, clk: model.FixedClock(time.UTC, testNow), l: slog.New(slog.DiscardHandler), areas: areas}
	pl := f.newLocator().places

	// Assert
	if len(areas) != 1 || areas["nah"] == nil {
		t.Errorf("areas = %v", areas)
	}
	if pl == nil || len(pl.Places) != 1 {
		t.Errorf("places not loaded: %+v", pl)
	}
	f.areas = nil
	if f.newLocator().places != nil {
		t.Error("places.json should only be read for an area or an address index")
	}
}
