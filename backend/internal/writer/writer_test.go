package writer

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/categories"
	"openlitfass/backend/internal/merge"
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
	out, err := WriteWith(filepath.Join(t.TempDir(), "events.json"), evs, Options{})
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
	again, _ := WriteWith(filepath.Join(t.TempDir(), "events.json"), []model.Event{
		{Title: "A", Date: day, StartTime: "10:00", Source: model.SourceRef{Name: "html"}, LastSeen: now},
	}, Options{})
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
			Location: model.Location{Name: "Hof\x1b", Address: "Weg 1\nMusterstadt"}, Organizer: "Verein e. V.",
			URL: "https://a.example/x\r\nX-INJECTED:1", Image: "data:image/png;base64,AAAA", Source: src("a"), LastSeen: now},
		{ID: "b", Title: "B", Date: day, URL: "javascript:alert(1)", Image: "javascript:alert(1)", Source: src("b"), LastSeen: now},
		{ID: "c", Title: "C", Date: day, URL: " https://c.example/termin ", Image: "https://c.example/bild.jpg", Source: src("c"), LastSeen: now},
		{ID: "d", Title: "D", Date: day, URL: "mailto:info@d.example", Image: "mailto:info@d.example", Source: src("d"), LastSeen: now},
	}

	// Act
	out, err := WriteWith(filepath.Join(t.TempDir(), "events.json"), evs, Options{BaseURL: "https://kalender.example/"})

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
		a.Location.Name != "Hof" || a.Location.Address != "Weg 1 Musterstadt" || a.Organizer != "Verein e. V." {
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

func ev(source, title, date, start string) model.Event {
	return model.Event{
		Title: title, Date: date, StartTime: start,
		Price:  model.Price{Free: false, Amount: nil},
		Source: model.SourceRef{Name: source, SourceID: title + date + start},
	}
}

func TestMergeNeverWithinOneSource(t *testing.T) {
	a := ev("fz", "Yoga", "2027-01-10", "18:00")
	a.Location.Name = "Raum 1"
	b := ev("fz", "Yoga", "2027-01-10", "18:00")
	b.Location.Name = "Raum 2"
	b.Source.SourceID = "other"
	out, err := WriteWith(filepath.Join(t.TempDir(), "e.json"), []model.Event{a, b}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[0].ID == out[1].ID {
		t.Fatalf("two rooms of one source must stay two events with distinct ids: %+v", out)
	}
	if !strings.HasSuffix(out[1].ID, "-2") {
		t.Errorf("second id should get a deterministic suffix, got %q", out[1].ID)
	}
}

func TestEventIDIsSourceIndependent(t *testing.T) {
	now := time.Now()
	d := now.Format("2006-01-02")
	run := func(src string) string {
		e := ev(src, "Lesung im Hof", d, "19:00")
		e.LastSeen = now
		out, err := WriteWith(filepath.Join(t.TempDir(), "e.json"), []model.Event{e}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return out[0].ID
	}
	a, b := run("venue"), run("aggregator")
	if a != b || !strings.HasPrefix(a, "lesung-im-hof-") {
		t.Errorf("ids %q / %q should be equal and readable", a, b)
	}
}
func titlesOf(events []model.Event) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.Title+" ["+strings.Join(e.Sources, ",")+"]")
	}
	sort.Strings(out)
	return out
}

func TestWriteKeepsIDsWhenTheFuzzyMergeWinnerChanges(t *testing.T) {
	// Arrange
	d := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	venue := func() model.Event { return ev("theater", "Sweeney Todd", d, "19:30") }
	agg := func() model.Event { return ev("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", d, "19:30") }
	opts := Options{Priority: map[string]int{"theater": 10}, FuzzyMerge: true}
	path := filepath.Join(t.TempDir(), "events.json")
	run := func(prev []model.Event, events ...model.Event) model.Event {
		t.Helper()
		opts.Previous = prev
		got, err := WriteWith(path, events, opts)
		if err != nil || len(got) != 1 {
			t.Fatalf("WriteWith: %v, %d events", err, len(got))
		}
		return got[0]
	}
	venueID, aggID := merge.EventID(merge.MatchKey(venue()), venue().Title), merge.EventID(merge.MatchKey(agg()), agg().Title)

	// Act
	merged := run(nil, venue(), agg())
	dropped := run([]model.Event{merged}, agg())
	back := run([]model.Event{dropped}, venue(), agg())

	// Assert
	if merged.ID != venueID || strings.Join(merged.Aliases, ",") != aggID {
		t.Errorf("merged: id %s aliases %v", merged.ID, merged.Aliases)
	}
	if dropped.ID != aggID || strings.Join(dropped.Aliases, ",") != venueID {
		t.Errorf("winner dropped: id %s aliases %v, want %s [%s]", dropped.ID, dropped.Aliases, aggID, venueID)
	}
	if back.ID != venueID || strings.Join(back.Aliases, ",") != aggID {
		t.Errorf("winner back: id %s aliases %v", back.ID, back.Aliases)
	}
}

func TestWriteAssignsFallbackCategoryAfterTheMerge(t *testing.T) {
	// Arrange: an event only the preferred source has without a category,
	// and one no source gives a category.
	cfg := categories.Config{Fallback: "Sonstiges"}
	both := ev("venue", "Lesung", "2030-12-20", "19:00")
	other := ev("aggregator", "Lesung", "2030-12-20", "19:00")
	other.Category, other.Categories = "Kultur", []string{"Kultur"}
	bare := ev("venue", "Treffen", "2030-12-21", "19:00")
	events := []model.Event{both, other, bare}
	path := filepath.Join(t.TempDir(), "events.json")
	priority := map[string]int{"venue": 1}
	without, err := WriteWith(path, slices.Clone(events), Options{Priority: priority})
	if err != nil {
		t.Fatal(err)
	}

	// Act
	got, err := WriteWith(path, events, Options{Priority: priority, Categories: cfg})
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Category != "Kultur" || got[1].Category != "Sonstiges" || got[1].Categories != nil {
		t.Fatalf("events = %+v", got)
	}
	if without[1].Category != "" || got[0].ID != without[0].ID || got[1].ID != without[1].ID {
		t.Errorf("without a fallback the category stays empty and ids are the same: %+v", without)
	}
}

// The second line of defence behind the mapping (#367): the file is encoded in
// full before anything is written, so a value JSON cannot hold leaves the last
// events.json as it was.
func TestWriteKeepsFileWhenEncodingFails(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "events.json")
	if err := os.WriteFile(path, []byte("previous"), 0o644); err != nil {
		t.Fatal(err)
	}
	amount := math.NaN()
	events := []model.Event{{Title: "x", Date: "2030-06-20", Price: model.Price{Amount: &amount}}}

	// Act
	_, err := WriteWith(path, events, Options{})

	// Assert
	if err == nil {
		t.Fatal("want an error")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "previous" {
		t.Errorf("events.json = %q, %v, want it unchanged", data, err)
	}
}

func TestAssumeDurationsAfterTheMerge(t *testing.T) {
	// The same event from two sources: only the second names its duration.
	event := func(source string, minutes int) model.Event {
		return model.Event{Title: "Lesung", Date: "2026-12-28", StartTime: "20:00", AssumedDuration: minutes, Source: model.SourceRef{Name: source, SourceID: source}}
	}
	events := mergeAll([]model.Event{event("first", 0), event("second", 108)}, map[string]int{"first": 2, "second": 1}, false)
	assumeDurations(events, func(string) int { return 30 }, nil)
	if len(events) != 1 || events[0].AssumedDuration != 120 {
		t.Errorf("events = %+v, want one of 120 minutes", events)
	}
}
