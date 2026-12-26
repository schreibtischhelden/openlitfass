package site

import (
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// The pages say where the tiles are: relative to the page for tiles of the
// site, also in the pages of a further language.
func TestBuildMapSource(t *testing.T) {
	const area = `"area":{"south":52.5,"west":13.4,"north":52.6,"east":13.5}`
	for name, tc := range map[string]struct {
		fields, option string
		want           map[string]string // page -> JSON in the element #map
	}{
		"OpenStreetMap": {"", "", map[string]string{
			eventsDir + "/index.html": `{"tiles":"https://tile.openstreetmap.org/{z}/{x}/{y}.png","minZoom":0,"maxZoom":17}`,
			placesDir + "/hof.html":   `{"tiles":"https://tile.openstreetmap.org/{z}/{x}/{y}.png","minZoom":0,"maxZoom":17}`,
			"places/index.html":       `{"tiles":"https://tile.openstreetmap.org/{z}/{x}/{y}.png","minZoom":0,"maxZoom":17}`,
			"404.html":                "",
		}},
		"own tiles": {`,"mapTiles":"tiles/{z}/{x}/{y}.webp","mapMaxZoom":16,"mapArea":{"south":52.5,"west":13.4,"north":52.6,"east":13.5}`, "", map[string]string{
			eventsDir + "/index.html": `{"tiles":"../tiles/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
			placesDir + "/hof.html":   `{"tiles":"../tiles/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
			"places/index.html":       `{"tiles":"../tiles/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
		}},
		"the option wins": {`,"mapTiles":"tiles/{z}/{x}/{y}.webp"`, "https://tiles.example/{z}/{x}/{y}", map[string]string{
			eventsDir + "/index.html": `{"tiles":"https://tiles.example/{z}/{x}/{y}","minZoom":12,"maxZoom":17}`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
			root := t.TempDir()
			instDir := filepath.Join(root, "inst")
			writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","languages":["de"]`+tc.fields+`}`)
			writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[]}`)
			writeFile(t, filepath.Join(instDir, "places.json"), `{"types":[{"name":"Kultur","icon":["M0 0"]}],
			  "places":[{"id":"hof","name":"Hof","type":"Kultur","lat":52.55,"lon":13.45}]}`)
			inst, err := instance.Load(instDir)
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(root, "out")

			// Act
			if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true, MapTiles: tc.option}, fixedNow, nil); err != nil {
				t.Fatal(err)
			}

			// Assert
			for file, want := range tc.want {
				_, rest, found := strings.Cut(readFile(t, filepath.Join(out, filepath.FromSlash(file))), `<script type="application/json" id="map">`)
				got, _, _ := strings.Cut(rest, "</script>")
				if got != want || found != (want != "") {
					t.Errorf("%s: map = %s, want %s", file, got, want)
				}
			}
		})
	}
}
