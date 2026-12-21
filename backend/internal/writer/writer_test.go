package writer

import (
	"path/filepath"
	"testing"
	"time"

	"openlitfass/backend/internal/model"
)

func TestWriteDerivesIDsForSourcesWithout(t *testing.T) {
	now := time.Now()
	day := now.Format("2006-01-02")
	evs := []model.Event{
		{Title: "A", Date: day, StartTime: "10:00", Source: model.SourceRef{Name: "html"}, LastSeen: now},
		{Title: "B", Date: day, StartTime: "12:00", Source: model.SourceRef{Name: "html"}, LastSeen: now},
		{Title: "A", Date: day, StartTime: "10:00", Source: model.SourceRef{Name: "html"}, LastSeen: now}, // real duplicate
	}
	out, err := Write(filepath.Join(t.TempDir(), "events.json"), evs, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("want 2 events (A, B; duplicate A merged), got %d", len(out))
	}
	if out[0].ID == out[1].ID {
		t.Errorf("distinct events got the same id %q", out[0].ID)
	}

	// Stable across runs.
	again, _ := Write(filepath.Join(t.TempDir(), "events.json"), []model.Event{
		{Title: "A", Date: day, StartTime: "10:00", Source: model.SourceRef{Name: "html"}, LastSeen: now},
	}, "", nil)
	if again[0].ID != out[0].ID {
		t.Errorf("id not stable: %q vs %q", again[0].ID, out[0].ID)
	}
}

func TestWriteCleansURLsAndControlCharacters(t *testing.T) {
	// Arrange
	now := time.Now()
	day := now.Format("2006-01-02")
	src := func(id string) model.SourceRef { return model.SourceRef{Name: "inbox", SourceID: id} }
	evs := []model.Event{
		{ID: "a", Title: "A\rX-INJECTED:1", Description: "eins\r\nzwei\rdrei\x00", Date: day, StartTime: "10:00\r\nX:1",
			Location: model.Location{Name: "Hof\x1b", Address: "Weg 1\nBerlin"}, Organizer: "Verein e. V.",
			URL: "https://a.example/x\r\nX-INJECTED:1", Image: "data:image/png;base64,AAAA", Source: src("a"), LastSeen: now},
		{ID: "b", Title: "B", Date: day, URL: "javascript:alert(1)", Image: "javascript:alert(1)", Source: src("b"), LastSeen: now},
		{ID: "c", Title: "C", Date: day, URL: " https://c.example/termin ", Image: "https://c.example/bild.jpg", Source: src("c"), LastSeen: now},
		{ID: "d", Title: "D", Date: day, URL: "mailto:info@d.example", Image: "mailto:info@d.example", Source: src("d"), LastSeen: now},
	}

	// Act
	out, err := Write(filepath.Join(t.TempDir(), "events.json"), evs, "https://kalender.example/", nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]model.Event{}
	for _, e := range out {
		byID[e.ID] = e
	}
	a := byID["a"]
	if a.Title != "A X-INJECTED:1" || a.Description != "eins\nzwei\ndrei" || a.StartTime != "10:00  X:1" ||
		a.Location.Name != "Hof" || a.Location.Address != "Weg 1 Berlin" || a.Organizer != "Verein e. V." {
		t.Errorf("control characters left in %+v", a)
	}
	if a.URL != "https://kalender.example/#a" || a.Image != "" {
		t.Errorf("event a: url %q, image %q; want the instance link and no image", a.URL, a.Image)
	}
	if b := byID["b"]; b.URL != "https://kalender.example/#b" || b.Image != "" {
		t.Errorf("event b: url %q, image %q; want the instance link and no image", b.URL, b.Image)
	}
	if c := byID["c"]; c.URL != "https://c.example/termin" || c.Image != "https://c.example/bild.jpg" {
		t.Errorf("event c: url %q, image %q; want both kept", c.URL, c.Image)
	}
	if d := byID["d"]; d.URL != "mailto:info@d.example" || d.Image != "" {
		t.Errorf("event d: url %q, image %q; want the mailto link and no image", d.URL, d.Image)
	}
}

func TestWriteFuzzyMergeIsOptIn(t *testing.T) {
	d := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	events := func() []model.Event {
		a := ev("theater", "Hänsel und Gretel", d, "18:00")
		b := ev("kulturkalender", "Hänsel und Gretel: Kaisersaal-Spezial", d, "18:00")
		return []model.Event{a, b}
	}
	dir := t.TempDir()

	// Act
	off, err := WriteWith(filepath.Join(dir, "off.json"), events(), Options{Priority: map[string]int{"theater": 1}})
	if err != nil {
		t.Fatal(err)
	}
	on, err := WriteWith(filepath.Join(dir, "on.json"), events(), Options{Priority: map[string]int{"theater": 1}, FuzzyMerge: true})
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	if len(off) != 2 {
		t.Fatalf("without fuzzyMerge both events stay: %v", titlesOf(off))
	}
	if len(on) != 1 {
		t.Fatalf("with fuzzyMerge they merge: %v", titlesOf(on))
	}
	ids := map[string]string{}
	for _, e := range off {
		ids[e.Source.Name] = e.ID
	}
	if on[0].ID != ids["theater"] {
		t.Errorf("merged id %q should be the winner's earlier id %q", on[0].ID, ids["theater"])
	}
	if len(on[0].Aliases) != 1 || on[0].Aliases[0] != ids["kulturkalender"] {
		t.Errorf("aliases %v should hold the merged-away id %q", on[0].Aliases, ids["kulturkalender"])
	}
}
