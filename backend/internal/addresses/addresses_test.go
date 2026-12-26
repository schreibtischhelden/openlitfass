package addresses

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// features is map data as osmium export writes it, one feature per line.
const features = `
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4000,52.5000]},"properties":{"addr:street":"Musterstraße","addr:housenumber":"4","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"MultiPolygon","coordinates":[[[[13.4000,52.5000],[13.4002,52.5000],[13.4002,52.5002],[13.4000,52.5000]]]]},"properties":{"building":"yes","addr:street":"Musterstraße","addr:housenumber":"4","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4010,52.5000]},"properties":{"addr:street":"Musterstraße","addr:housenumber":"6A","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4020,52.5000]},"properties":{"addr:street":"Musterstraße","addr:housenumber":"8-10","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4030,52.5000]},"properties":{"addr:street":"Musterstraße","addr:housenumber":"65/66","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4040,52.5000]},"properties":{"addr:street":"Musterstraße","addr:housenumber":"70/2","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4500,52.5500]},"properties":{"addr:street":"Musterstraße","addr:housenumber":"4","addr:postcode":"00000"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4000,52.5100]},"properties":{"addr:street":"Straße 246","addr:housenumber":"12","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4000,52.5100]},"properties":{"addr:street":"Doppelweg","addr:housenumber":"1","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4000,52.5200]},"properties":{"addr:street":"Doppelweg","addr:housenumber":"1","addr:postcode":"99999"}}
{"type":"Feature","geometry":{"type":"LineString","coordinates":[[13.4000,52.5000],[13.4020,52.5000],[13.4040,52.5000]]},"properties":{"highway":"residential","name":"Musterstraße"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4100,52.5000]},"properties":{"place":"square","name":"Beispielplatz"}}
{"type":"Feature","geometry":{"type":"LineString","coordinates":[[13.4000,52.5000],[13.4300,52.5000]]},"properties":{"highway":"primary","name":"Lange Allee"}}
{"type":"Feature","geometry":{"type":"LineString","coordinates":[[13.4000,52.5000],[13.4010,52.5000]]},"properties":{"highway":"residential","name":"Zweimal-Weg"}}
{"type":"Feature","geometry":{"type":"LineString","coordinates":[[13.4060,52.5000],[13.4070,52.5000]]},"properties":{"highway":"residential","name":"Zweimal-Weg"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4000,52.5300]},"properties":{"highway":"bus_stop","name":"Rathaus"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[13.4000,52.5300]},"properties":{"ele":"51"}}
`

func build(t *testing.T) *Index {
	t.Helper()
	x, err := Build(strings.NewReader(features))
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestFind(t *testing.T) {
	t.Parallel()
	x := build(t)
	tests := []struct {
		name, address string
		want          Point // the zero Point: not found
	}{
		{"street and number", "Musterstraße 4, 99999 Musterstadt", Point{52.50005, 13.40005}},
		{"after a venue and a room", "Haus der Beispiele, Raum 2, Musterstraße 4, 99999 Musterstadt", Point{52.50005, 13.40005}},
		{"abbreviated, no space", "musterstr.4, 99999 Musterstadt", Point{52.50005, 13.40005}},
		{"abbreviated without a full stop", "Muster-Str 4, 99999", Point{52.50005, 13.40005}},
		{"without commas", "Musterstr. 4 99999 Musterstadt", Point{52.50005, 13.40005}},
		{"postcode apart from the town", "Musterstraße 4, Ortsteil, Musterstadt, 99999, Deutschland", Point{52.50005, 13.40005}},
		{"rear building", "Musterstraße 4 Hinterhaus, 99999 Musterstadt", Point{52.50005, 13.40005}},
		{"floor in brackets", "Musterstraße 4 (2. OG), 99999 Musterstadt", Point{52.50005, 13.40005}},
		{"the postcode decides between two streets", "Musterstraße 4, 00000 Musterstadt", Point{52.55, 13.45}},
		{"letter", "Musterstraße 6 a, 99999 Musterstadt", Point{52.5, 13.401}},
		{"letter the map does not know", "Musterstraße 4c, 99999 Musterstadt", Point{52.50005, 13.40005}},
		{"end of a range in the map", "Musterstraße 10, 99999 Musterstadt", Point{52.5, 13.402}},
		{"range", "Musterstraße 8–10, 99999 Musterstadt", Point{52.5, 13.402}},
		{"range whose start is not known", "Musterstraße 9-10, 99999 Musterstadt", Point{52.5, 13.402}},
		{"pair in the map", "Musterstraße 66, 99999 Musterstadt", Point{52.5, 13.403}},
		{"number in the name", "Straße 246 12, 99999 Musterstadt", Point{52.51, 13.4}},
		{"middle of the street", "Musterstraße, 99999 Musterstadt", Point{52.5, 13.402}},
		{"square", "Beispielpl., 99999 Musterstadt", Point{52.5, 13.41}},

		{"no postcode", "Musterstraße 6a, Musterstadt", Point{52.5, 13.401}},
		{"no postcode and no town", "Haus der Beispiele, Musterstr. 6a", Point{52.5, 13.401}},
		{"no postcode, a square", "Beispielplatz, Musterstadt", Point{52.5, 13.41}},

		{"empty", "", Point{}},
		{"no postcode, unknown number", "Musterstraße 99, Musterstadt", Point{}},
		{"no postcode, long street", "Lange Allee, Musterstadt", Point{}},
		{"postcode of another town", "Musterstraße 4, 00001 Anderswo", Point{}},
		{"unknown street", "Unbekannter Weg 4, 99999 Musterstadt", Point{}},
		{"unknown number", "Musterstraße 99, 99999 Musterstadt", Point{}},
		{"a flat is not a house", "Musterstraße 2, 99999 Musterstadt", Point{}},
		{"the same address twice in the map", "Doppelweg 1, 99999 Musterstadt", Point{}},
		{"long street", "Lange Allee, 99999 Musterstadt", Point{}},
		{"street in two parts of the town", "Zweimal-Weg, 99999 Musterstadt", Point{}},
		{"corner", "Musterstraße Ecke Beispielplatz, 99999 Musterstadt", Point{}},
		{"two streets", "Musterstraße, Beispielplatz, 99999 Musterstadt", Point{}},
		{"bus stop", "Rathaus, 99999 Musterstadt", Point{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := x.Find(tt.address)
			if want := tt.want != (Point{}); (err == nil) != want {
				t.Fatalf("Find(%q) = %v, %v, want found %v", tt.address, got, err, want)
			}
			if math.Abs(got[0]-tt.want[0]) > 2e-5 || math.Abs(got[1]-tt.want[1]) > 2e-5 {
				t.Errorf("Find(%q) = %v, want %v", tt.address, got, tt.want)
			}
		})
	}
}

func TestFindSeveral(t *testing.T) {
	t.Parallel()
	x := build(t)
	for address, want := range map[string]error{
		"Musterstraße 4, Musterstadt":                    ErrSeveral, // in both postcodes
		"Musterstraße, Beispielplatz, 99999 Musterstadt": ErrSeveral,
		"Musterstraße 4, 00001 Anderswo":                 ErrNotFound,
		"Unbekannter Weg 4, Musterstadt":                 ErrNotFound,
		"Musterstraße 4, 99999 oder 00000 Musterstadt":   ErrSeveral,
	} {
		if got, err := x.Find(address); !errors.Is(err, want) {
			t.Errorf("Find(%q) = %v, %v, want %v", address, got, err, want)
		}
	}
}

func TestFindWithoutIndex(t *testing.T) {
	t.Parallel()
	var x *Index
	if _, err := x.Find("Musterstraße 4, 99999 Musterstadt"); !errors.Is(err, ErrNotFound) {
		t.Error("a missing index finds nothing")
	}
}

func TestLoad(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	data, err := json.Marshal(build(t))
	if err != nil {
		t.Fatal(err)
	}

	x, err := Load(write("good.json", string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.Find("Musterstraße 4, 99999 Musterstadt"); err != nil || x.License != License {
		t.Errorf("a written index must find the same after loading, with its licence (%q)", x.License)
	}
	if x, err := Load(filepath.Join(dir, "missing.json")); x != nil || err != nil {
		t.Errorf("missing file: %v, %v, want nil, nil", x, err)
	}
	for name, body := range map[string]string{
		"not-json.json": `<html>`,
		"empty.json":    `{}`,
		"number.json":   `{"streets":[{"name":"A","numbers":{"1":{"2":[91,13]}}}]}`,
		"middle.json":   `{"streets":[{"name":"A","middle":[0,0]}]}`,
	} {
		if _, err := Load(write(name, body)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestBuildRejectsBrokenData(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"nothing":     ``,
		"no numbers":  `{"geometry":{"coordinates":[13.4,52.5]},"properties":{"place":"square","name":"Beispielplatz"}}`,
		"cut off":     `{"geometry":{"coordin`,
		"coordinates": `{"geometry":{"coordinates":["x"]},"properties":{}}`,
		"range":       `{"geometry":{"coordinates":[13.4,95]},"properties":{}}`,
		"one number":  `{"geometry":{"coordinates":[13.4]},"properties":{}}`,
	} {
		if _, err := Build(strings.NewReader(body)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func FuzzFind(f *testing.F) {
	x, err := Build(strings.NewReader(features))
	if err != nil {
		f.Fatal(err)
	}
	f.Add("Musterstraße 4, 99999 Musterstadt")
	f.Add("Musterstraße 4, Musterstadt")
	f.Add("Straße 246 12 99999 str. pl.")
	f.Fuzz(func(t *testing.T, address string) {
		if p, err := x.Find(address); err == nil && !p.valid() {
			t.Errorf("Find(%q) = %v", address, p)
		}
	})
}
