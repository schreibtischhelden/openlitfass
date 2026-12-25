package places

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/model"
)

func write(t testing.TB, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMissingIsNotAnError(t *testing.T) {
	f, err := load(filepath.Join(t.TempDir(), FileName))
	if err != nil || f != nil {
		t.Errorf("got %v, %v; want nil, nil", f, err)
	}
}

func TestLoadValidates(t *testing.T) {
	types := `"types":[{"name":"Park","icon":["M0 0"]}]`
	for name, body := range map[string]string{
		"bad id":            `{` + types + `,"places":[{"id":"Großer See","name":"x","type":"Park"}]}`,
		"dup id":            `{` + types + `,"places":[{"id":"a","name":"x","type":"Park"},{"id":"a","name":"y","type":"Park"}]}`,
		"no name":           `{` + types + `,"places":[{"id":"a","type":"Park"}]}`,
		"unknown type":      `{` + types + `,"places":[{"id":"a","name":"x","type":"Zoo"}]}`,
		"type no icon":      `{"types":[{"name":"Park"}],"places":[]}`,
		"url with userinfo": `{` + types + `,"places":[{"id":"a","name":"x","type":"Park","url":"https://termine.musterstadt.test@evil.example/"}]}`,
		"url not http":      `{` + types + `,"places":[{"id":"a","name":"x","type":"Park","url":"javascript:alert(1)"}]}`,
	} {
		if _, err := load(write(t, body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	f, err := load(write(t, `{`+types+`,"places":[{"id":"weisser-see","name":"Weißer Teich","type":"Park"}]}`))
	if err != nil || len(f.Places) != 1 {
		t.Fatalf("valid file: %v, %+v", err, f)
	}
}

func TestMatches(t *testing.T) {
	ev := func(name, addr string) model.Event {
		return model.Event{Location: model.Location{Name: name, Address: addr}}
	}
	musterhof := Place{Name: "Theater im Musterhof"}
	if !musterhof.Matches(ev("THEATER IM MUSTERHOF", "")) {
		t.Error("name match should ignore case")
	}
	brot := Place{Name: "Beispielkino", Match: []string{"Beispielkino", "Musterstraße 15"}}
	if !brot.Matches(ev("KINO Beispielkino", "")) || !brot.Matches(ev("Kino", "Musterstraße 15, 99999 Musterstadt")) {
		t.Error("match list should hit name and address")
	}
	see := Place{Name: "Park am Weißen Teich", Match: []string{"Weißer Teich"}}
	if !see.Matches(ev("Am Weisser Teich", "")) {
		t.Error("ß and ss should be equal")
	}
	if musterhof.Matches(ev("Beispielkino", "")) {
		t.Error("unrelated place must not match")
	}
	if got := Fold("Straße Ü"); !strings.Contains(got, "strasse u") {
		t.Errorf("Fold = %q", got)
	}
}

func TestLoadValidatesRefs(t *testing.T) {
	types := `"types":[{"name":"Park","icon":["M0 0"]}]`
	for name, places := range map[string]string{
		"empty ref":      `[{"id":"a","name":"x","type":"Park","refs":[""]}]`,
		"padded ref":     `[{"id":"a","name":"x","type":"Park","refs":[" vow:1"]}]`,
		"ref is an id":   `[{"id":"a","name":"x","type":"Park"},{"id":"b","name":"y","type":"Park","refs":["a"]}]`,
		"ref used twice": `[{"id":"a","name":"x","type":"Park","refs":["vow:1"]},{"id":"b","name":"y","type":"Park","refs":["vow:1"]}]`,
	} {
		if _, err := load(write(t, `{`+types+`,"places":`+places+`}`)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestPlaceForResolutionOrder(t *testing.T) {
	// Arrange
	f, err := load(write(t, `{"types":[{"name":"Treff","icon":["M0 0"]}],"places":[
	  {"id":"kulturzentrum","name":"Beispiel-Kulturzentrum","type":"Treff","match":["Musterstraße 7"]},
	  {"id":"bike-kitchen","name":"Bike Kitchen","type":"Treff","refs":["vow:5809"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	at := func(place, name string) model.Event {
		return model.Event{Place: place, Location: model.Location{Name: name}}
	}
	tests := []struct {
		name      string
		ev        model.Event
		wantID    string
		wantKnown bool
	}{
		{"ref beats match terms", at("vow:5809", "Musterstraße 7"), "bike-kitchen", true},
		{"place id works as reference", at("kulturzentrum", "Woanders"), "kulturzentrum", true},
		{"unknown ref falls back to match terms", at("vow:1", "Musterstraße 7"), "kulturzentrum", false},
		{"no ref uses match terms", at("", "Musterstraße 7"), "kulturzentrum", true},
		{"nothing fits", at("", "Woanders"), "", true},
	}
	for _, tt := range tests {
		// Act
		p, known := f.PlaceFor(tt.ev)

		// Assert
		got := ""
		if p != nil {
			got = p.ID
		}
		if got != tt.wantID || known != tt.wantKnown {
			t.Errorf("%s: got %q, known %t; want %q, %t", tt.name, got, known, tt.wantID, tt.wantKnown)
		}
	}
}

func TestAssignSetsPlaceIDAndReportsUnknownRefsOnce(t *testing.T) {
	// Arrange
	f := &File{Places: []Place{{ID: "hof", Name: "Hof", Refs: []string{"osm:1"}}}}
	events := []model.Event{
		{Place: "osm:1"},
		{Place: "vow:9", Location: model.Location{Name: "Am Hof"}},
		{Place: "vow:9"},
		{Place: "vow:2", PlaceID: "stale"},
	}

	// Act
	unknown := f.Assign(events)

	// Assert
	for i, want := range []string{"hof", "hof", "", ""} {
		if events[i].PlaceID != want {
			t.Errorf("event %d: placeId %q, want %q", i, events[i].PlaceID, want)
		}
	}
	if strings.Join(unknown, ",") != "vow:2,vow:9" {
		t.Errorf("unknown refs = %v", unknown)
	}
}

func TestLoadHours(t *testing.T) {
	types := `"types":[{"name":"Park","icon":["M0 0"]}]`
	f, err := load(write(t, `{`+types+`,"publicHolidays":"feiertage","places":[{"id":"a","name":"x","type":"Park","hours":"Mo-Fr 10:00-18:00; PH off","hoursView":[{"rows":[]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := f.Places[0]
	if len(p.HoursRules) != 2 || p.HoursView != nil {
		t.Errorf("hours not parsed: %+v", p)
	}
	for name, body := range map[string]string{
		"bad hours":           `{` + types + `,"places":[{"id":"a","name":"x","type":"Park","hours":"Mo-Fr 9-18"}]}`,
		"PH without holidays": `{` + types + `,"places":[{"id":"a","name":"x","type":"Park","hours":"PH off"}]}`,
	} {
		if _, err := load(write(t, body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// load is Load with a fixed clock in the default zone.
func load(path string) (*File, error) {
	loc, err := model.LoadLocation(model.DefaultTimezone)
	if err != nil {
		return nil, err
	}
	return Load(path, model.FixedClock(loc, time.Date(2026, 12, 14, 12, 0, 0, 0, loc)))
}

func TestLoadRefusesUnknownFields(t *testing.T) {
	types := `"types":[{"name":"Park","icon":["M0 0"]}]`
	for name, tc := range map[string]struct{ body, field string }{
		"top level": {`{` + types + `,"places":[],"public_holidays":"x"}`, `"public_holidays"`},
		"place":     {`{` + types + `,"places":[{"id":"a","name":"x","type":"Park","openinghours":"x","adress":"y"}]}`, `"places[0].adress"`},
		"origin":    {`{` + types + `,"places":[{"id":"a","name":"x","type":"Park","origin":{"hours":{"name":"n","cheked":"2026-01-01"}}}]}`, `"places[0].origin.hours.cheked"`},
		"type":      {`{"types":[{"name":"Park","icon":["M0 0"],"colour":"red"}],"places":[]}`, `"types[0].colour"`},
	} {
		_, err := load(write(t, tc.body))
		if err == nil || !strings.Contains(err.Error(), "unknown field") || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("%s: err = %v, want an unknown field error naming %s", name, err, tc.field)
		}
	}
}

// TestPlaceForFoldedTerms checks that the terms folded by Load give the
// same result as Matches on a place that Load did not make, and that the
// first place in file order wins.
func TestPlaceForFoldedTerms(t *testing.T) {
	// Arrange
	f, err := load(write(t, `{"types":[{"name":"Ort","icon":["M0 0"]}],"places":[
	  {"id":"see","name":"Park am Weißen Teich","type":"Ort","match":["Weißer Teich"]},
	  {"id":"hoefe","name":"Grüne Höfe","type":"Ort"},
	  {"id":"strasse","name":"Straße","type":"Ort","match":["","GRUENSTRASSE","Grünstraße 7"]},
	  {"id":"musterhof","name":"Theater im Musterhof","type":"Ort","match":[]},
	  {"id":"nichts","name":"Nichts","type":"Ort","match":[""]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, location, address, want string
	}{
		{"ss for ß", "Am Weisser Teich", "", "see"},
		{"ß for ss", "WEIẞER TEICH", "", "see"},
		{"umlaut in name without match", "GRÜNE HÖFE", "", "hoefe"},
		{"accents ignored", "Grune Hofe", "", "hoefe"},
		{"term in address", "Kino", "Grunstraße 7, 99999 Musterstadt", "strasse"},
		{"ue is not ü", "", "Gruenstrasse 1", "strasse"},
		{"first place wins", "Grüne Höfe am Weißer Teich", "", "see"},
		{"earlier place wins over longer term", "Grüne Höfe", "Grünstraße 7", "hoefe"},
		{"empty match list uses the name", "theater im musterhof", "", "musterhof"},
		{"term across name and address", "Theater im", "Musterhof", "musterhof"},
		{"empty term matches nothing", "Nichts", "", ""},
		{"empty location", "", "", ""},
	}
	for _, tt := range tests {
		e := model.Event{Location: model.Location{Name: tt.location, Address: tt.address}}

		// Act
		p, _ := f.PlaceFor(e)

		// Assert
		got := ""
		if p != nil {
			got = p.ID
		}
		if got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
		for i := range f.Places {
			plain := Place{Name: f.Places[i].Name, Match: f.Places[i].Match}
			if plain.Matches(e) != f.Places[i].Matches(e) {
				t.Errorf("%s: %s: loaded and plain place disagree", tt.name, f.Places[i].ID)
			}
		}
	}
}
