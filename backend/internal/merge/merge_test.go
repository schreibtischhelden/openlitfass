package merge

import (
	"strings"
	"testing"

	"openlitfass/backend/internal/model"
)

func ev(source, title, date, start string) model.Event {
	return model.Event{
		Title: title, Date: date, StartTime: start,
		Price:  model.Price{Free: false, Amount: nil},
		Source: model.SourceRef{Name: source, SourceID: title + date + start},
	}
}

func TestMergeAcrossSources(t *testing.T) {
	d := "2027-01-10"
	venue := ev("peter-edel", "Rudelsingen - Das Original aus Münster [AUSVERKAUFT!]", d, "20:00")
	venue.Location = model.Location{Name: "Peter Edel"}
	agg := ev("berlin-de", "RUDELSINGEN – das Original aus Muenster", d, "20:00")
	agg.Location = model.Location{Name: "Bildungs- und Kulturzentrum Peter Edel", Address: "Berliner Allee 125, 13088 Berlin"}
	agg.Description = "Singen im Rudel."
	price := 18.0
	agg.Price = model.Price{Amount: &price}
	agg.Cancelled = true
	agg.Postponed = true
	agg.SoldOut = true

	other := ev("brotfabrik", "Übergang", d, "20:00") // same time, different event

	out := AcrossSources([]model.Event{agg, venue, other}, map[string]int{"peter-edel": 10})
	if len(out) != 2 {
		t.Fatalf("want 2 events, got %d: %+v", len(out), out)
	}
	m := out[0]
	if m.Source.Name != "peter-edel" || m.Title != venue.Title {
		t.Errorf("higher priority source should win, got %s %q", m.Source.Name, m.Title)
	}
	if strings.Join(m.Sources, ",") != "peter-edel,berlin-de" {
		t.Errorf("sources = %v", m.Sources)
	}
	if m.Location.Name != "Peter Edel" || m.Location.Address != agg.Location.Address {
		t.Errorf("location should keep the winner's name and fill the address: %+v", m.Location)
	}
	if m.Description != "Singen im Rudel." || m.Price.Amount == nil || *m.Price.Amount != 18 {
		t.Errorf("gaps not filled: %q %+v", m.Description, m.Price)
	}
	if !m.Cancelled {
		t.Error("a cancellation from any source should win")
	}
	if !m.Postponed || !m.SoldOut {
		t.Error("postponed and sold out from any source should win")
	}
	if len(out[1].Sources) != 1 || out[1].Sources[0] != "brotfabrik" {
		t.Errorf("unmerged event should list its own source: %v", out[1].Sources)
	}
}

func TestMergeRespectsPostcodes(t *testing.T) {
	a := ev("a", "Kiezcafé", "2027-01-10", "16:00")
	a.Location.Address = "Pistoriusstraße 23, 13086 Berlin"
	b := ev("b", "Kiezcafé", "2027-01-10", "16:00")
	b.Location.Address = "Musterweg 1, 10437 Berlin"
	if out := AcrossSources([]model.Event{a, b}, nil); len(out) != 2 {
		t.Errorf("different postcodes must not be merged, got %d", len(out))
	}
}

func TestMergeFillsPlaceReference(t *testing.T) {
	// Arrange
	venue := ev("venue", "Konzert", "2030-01-01", "20:00")
	aggregator := ev("aggregator", "Konzert", "2030-01-01", "20:00")
	aggregator.Place = "vow:5809"

	// Act
	got := AcrossSources([]model.Event{venue, aggregator}, map[string]int{"venue": 1})

	// Assert
	if len(got) != 1 || got[0].Place != "vow:5809" {
		t.Errorf("merged = %+v", got)
	}
}

func TestMergeKeepsImportedOnlyWhenEverySourceImported(t *testing.T) {
	// Arrange
	own := ev("venue", "Konzert", "2030-01-01", "20:00")
	importedA := ev("nachbar", "Konzert", "2030-01-01", "20:00")
	importedA.Imported = true
	importedB := ev("andere", "Konzert", "2030-01-01", "20:00")
	importedB.Imported = true

	// Act
	mixed := AcrossSources([]model.Event{importedA, own}, map[string]int{"nachbar": 5})
	onlyImported := AcrossSources([]model.Event{importedA, importedB}, nil)

	// Assert
	if len(mixed) != 1 || mixed[0].Imported {
		t.Errorf("an event also reported by an own source is not imported: %+v", mixed)
	}
	if len(onlyImported) != 1 || !onlyImported[0].Imported {
		t.Errorf("an event only taken over from instances stays imported: %+v", onlyImported)
	}
}
