package site

import (
	"os"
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
		dark           bool              // site/tiles/dark/ is there
		want           map[string]string // page -> JSON in the element #map
	}{
		"OpenStreetMap": {"", "", true, map[string]string{
			eventsDir + "/index.html": `{"tiles":"https://tile.openstreetmap.org/{z}/{x}/{y}.png","minZoom":0,"maxZoom":17}`,
			placesDir + "/hof.html":   `{"tiles":"https://tile.openstreetmap.org/{z}/{x}/{y}.png","minZoom":0,"maxZoom":17}`,
			"places/index.html":       `{"tiles":"https://tile.openstreetmap.org/{z}/{x}/{y}.png","minZoom":0,"maxZoom":17}`,
			"404.html":                "",
		}},
		"own tiles": {`,"mapTiles":"tiles/{z}/{x}/{y}.webp","mapMaxZoom":16,"mapArea":{"south":52.5,"west":13.4,"north":52.6,"east":13.5}`, "", false, map[string]string{
			eventsDir + "/index.html": `{"tiles":"../tiles/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
			placesDir + "/hof.html":   `{"tiles":"../tiles/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
			"places/index.html":       `{"tiles":"../tiles/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
		}},
		"own tiles with a dark set": {`,"mapTiles":"tiles/{z}/{x}/{y}.webp","mapMaxZoom":16,"mapArea":{"south":52.5,"west":13.4,"north":52.6,"east":13.5}`, "", true, map[string]string{
			eventsDir + "/index.html": `{"tiles":"../tiles/{z}/{x}/{y}.webp","darkTiles":"../tiles/dark/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
			placesDir + "/hof.html":   `{"tiles":"../tiles/{z}/{x}/{y}.webp","darkTiles":"../tiles/dark/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
			"places/index.html":       `{"tiles":"../tiles/{z}/{x}/{y}.webp","darkTiles":"../tiles/dark/{z}/{x}/{y}.webp",` + area + `,"minZoom":12,"maxZoom":16}`,
		}},
		"the option wins": {`,"mapTiles":"tiles/{z}/{x}/{y}.webp"`, "https://tiles.example/{z}/{x}/{y}", true, map[string]string{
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
			if tc.dark {
				writeFile(t, filepath.Join(instDir, "site", "tiles", "dark", "12", "2200", "1343.webp"), "tile")
			}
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

func TestDarkTilesOf(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	for _, dir := range []string{"dark", "tiles/dark", "tiles/town/dark"} {
		if err := os.MkdirAll(filepath.Join(out, "site", filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(out, "dark"), 0o755); err != nil {
		t.Fatal(err)
	}
	for tiles, want := range map[string]string{
		"tiles/{z}/{x}/{y}.webp":                "tiles/dark/{z}/{x}/{y}.webp",
		"tiles/town/z{z}/{x}/{y}.webp":          "tiles/town/dark/z{z}/{x}/{y}.webp",
		"{z}/{x}/{y}.webp":                      "dark/{z}/{x}/{y}.webp",
		"other/{z}/{x}/{y}.webp":                "",
		"../{z}/{x}/{y}.webp":                   "",
		"https://tiles.example/{z}/{x}/{y}.png": "",
		"":                                      "",
	} {
		if got := darkTilesOf(filepath.Join(out, "site"), tiles); got != want {
			t.Errorf("darkTilesOf(%q) = %q, want %q", tiles, got, want)
		}
	}
}
