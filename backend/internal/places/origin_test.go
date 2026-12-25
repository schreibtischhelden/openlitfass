package places

import (
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/model"
)

func withNow(t *testing.T, s string) model.Clock {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	loc, err := model.LoadLocation(model.DefaultTimezone)
	if err != nil {
		t.Fatal(err)
	}
	return model.FixedClock(loc, at)
}

func originPlaces(place string) string {
	return `{"types":[{"name":"Markt","icon":["M0 0"]}],"places":[` + place + `]}`
}

func TestLoadKeepsOrigin(t *testing.T) {
	// Arrange
	clk := withNow(t, "2026-12-14T12:00:00Z")
	body := originPlaces(`{"id":"antonplatz","name":"Wochenmarkt","type":"Markt","hours":"Tu,Fr 09:00-18:00",
		"origin":{"hours":{"name":"OpenStreetMap","url":"https://www.openstreetmap.org/way/1","checked":"2026-11-22","unconfirmed":true}}}`)

	// Act
	f, err := Load(write(t, body), clk)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	want := Origin{Name: "OpenStreetMap", URL: "https://www.openstreetmap.org/way/1", Checked: "2026-11-22", Unconfirmed: true}
	if got := f.Places[0].Origin["hours"]; got != want {
		t.Errorf("origin = %+v, want %+v", got, want)
	}
}

func TestLoadValidatesOrigin(t *testing.T) {
	clk := withNow(t, "2026-12-14T23:30:00Z") // already 15 December in Berlin
	for name, tc := range map[string]struct{ origin, want string }{
		"unknown key":   {`"lat":{"name":"OSM"}`, `origin "lat": not a place detail`},
		"empty field":   {`"season":{"name":"OSM"}`, `origin "season": the place has no season`},
		"no name":       {`"hours":{"name":" "}`, `origin "hours": name is missing`},
		"long name":     {`"hours":{"name":"` + strings.Repeat("x", 101) + `"}`, "longer than 100"},
		"javascript":    {`"hours":{"name":"OSM","url":"javascript:alert(1)"}`, "absolute http or https"},
		"relative url":  {`"hours":{"name":"OSM","url":"/way/1"}`, "absolute http or https"},
		"bad date":      {`"hours":{"name":"OSM","checked":"22.11.2026"}`, "must be a date YYYY-MM-DD"},
		"no such day":   {`"hours":{"name":"OSM","checked":"2026-02-30"}`, "must be a date YYYY-MM-DD"},
		"future":        {`"hours":{"name":"OSM","checked":"2026-12-17"}`, "is in the future"},
		"names the key": {`"address":{"name":""}`, `place "a": origin "address"`},
	} {
		t.Run(name, func(t *testing.T) {
			body := originPlaces(`{"id":"a","name":"x","type":"Markt","address":"Marktplatz","hours":"Mo 10:00-12:00","origin":{` + tc.origin + `}}`)
			_, err := Load(write(t, body), clk)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestLoadOriginCheckedToleratesOneDay(t *testing.T) {
	// Arrange: 14 December in the instance zone, so the 15th is tomorrow.
	clk := withNow(t, "2026-12-14T08:00:00Z")
	body := originPlaces(`{"id":"a","name":"x","type":"Markt","hours":"Mo 10:00-12:00",
		"origin":{"hours":{"name":"OSM","checked":"2026-12-15"}}}`)

	// Act
	_, err := Load(write(t, body), clk)

	// Assert
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}
