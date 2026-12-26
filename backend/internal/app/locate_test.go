package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/writer"
)

const addressIndex = `{"streets":[
	{"name":"Musterstraße","numbers":{"99999":{"4":[52.5,13.4],"6":[52.6,13.5]}}}]}`

// locateInstance is an instance with two events, at an address and at a
// place, and index as its address index ("": none).
func locateInstance(t *testing.T, index string) instance.Instance {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"instance.json":     `{"schemaVersion":"0.16.0","name":"test.example","timezone":"UTC","mapArea":{"south":52,"west":13,"north":53,"east":14}}`,
		"categories.json":   `{"fallback":"Kultur","categories":[{"name":"Kultur","icon":["M0 0"]}]}`,
		"places.json":       `{"types":[{"name":"Ort","icon":["M0 0"]}],"places":[{"id":"haus","name":"Haus","type":"Ort","address":"Musterstr. 6, 99999 Musterstadt"}]}`,
		"inbox/lesung.json": `{"title":"Lesung","date":"2099-01-02","startTime":"18:00","location":{"name":"Saal","address":"Musterstraße 4, 99999 Musterstadt"}}`,
		"inbox/fest.json":   `{"title":"Fest","date":"2099-01-03","startTime":"18:00","location":{"name":"Haus","address":"Musterstraße 6, 99999 Musterstadt"}}`,
	}
	if index != "" {
		files["cache/addresses.json"] = index
	}
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inst, err := instance.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func fetchLocated(t *testing.T, inst instance.Instance) (events map[string]model.Event, log string) {
	t.Helper()
	l, buf := captureLog()
	now := func() time.Time { return time.Date(2098, 12, 1, 12, 0, 0, 0, time.UTC) }
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.Fetch{}, now, l)
	if err != nil || !res.Written {
		t.Fatalf("Fetch: written %v, %v\n%s", res.Written, err, buf)
	}
	list, err := writer.LoadPrevious(inst.EventsOutput())
	if err != nil {
		t.Fatal(err)
	}
	events = map[string]model.Event{}
	for _, e := range list {
		events[e.Title] = e
	}
	return events, buf.String()
}

func TestFetchLooksAddressesUp(t *testing.T) {
	t.Parallel()
	inst := locateInstance(t, addressIndex)

	events, _ := fetchLocated(t, inst)

	if loc := events["Lesung"].Location; loc.Lat == nil || *loc.Lat != 52.5 || *loc.Lng != 13.4 {
		t.Errorf("event at an address: %+v", loc)
	}
	if loc := events["Fest"].Location; loc.Lat != nil {
		t.Errorf("event at a place: %v, want none of its own", *loc.Lat)
	}
	found, err := places.LoadCoordinates(inst.Path("data", places.CoordinatesFile))
	if err != nil || found["haus"].Lat != 52.6 || found["haus"].Lon != 13.5 {
		t.Errorf("place without coordinates: %v, %v", found, err)
	}
}

func TestFetchLooksUpAddressesWithoutPostcode(t *testing.T) {
	t.Parallel()
	const twoTowns = `{"streets":[{"name":"Musterstraße","numbers":{"99999":{"4":[52.5,13.4],"6":[52.6,13.5]},"00000":{"6":[52.7,13.6]}}}]}`
	inst := locateInstance(t, twoTowns)
	for name, number := range map[string]string{"einmal": "4", "zweimal": "6"} {
		body := `{"title":"` + name + `","date":"2099-01-04","startTime":"18:00","location":{"name":"` + name + `","address":"Musterstraße ` + number + `, Musterstadt"}}`
		if err := os.WriteFile(inst.Path("inbox", name+".json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	events, log := fetchLocated(t, inst)

	if loc := events["einmal"].Location; loc.Lat == nil || *loc.Lat != 52.5 {
		t.Errorf("one match: %+v", loc)
	}
	if loc := events["zweimal"].Location; loc.Lat != nil {
		t.Errorf("two matches: %v, want no coordinates", *loc.Lat)
	}
	if !strings.Contains(log, "match several places") || !strings.Contains(log, "Musterstraße 6, Musterstadt") || strings.Contains(log, "[Musterstraße 4, Musterstadt") {
		t.Errorf("log must name the address with two matches only:\n%s", log)
	}
}

func TestFetchWithoutUsableAddressIndex(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, index, log string }{
		{"missing", "", "no address index"},
		{"broken", "{", "address index not usable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			inst := locateInstance(t, tt.index)
			// The coordinates of the last run stay.
			path := inst.Path("data", places.CoordinatesFile)
			if err := places.WriteCoordinates(path, map[string]places.Coordinates{"haus": {Address: "a", Lat: 1, Lon: 2}}); err != nil {
				t.Fatal(err)
			}

			events, log := fetchLocated(t, inst)

			if len(events) != 2 || events["Lesung"].Location.Lat != nil {
				t.Errorf("events: %+v", events)
			}
			if !strings.Contains(log, tt.log) {
				t.Errorf("log lacks %q:\n%s", tt.log, log)
			}
			if found, err := places.LoadCoordinates(path); err != nil || len(found) != 1 {
				t.Errorf("coordinates of the last run: %v, %v", found, err)
			}
		})
	}
}
