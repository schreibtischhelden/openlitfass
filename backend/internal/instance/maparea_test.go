package instance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMap(t *testing.T) {
	const area = `"mapArea":{"south":52.5,"west":13.4,"north":52.6,"east":13.5}`
	for name, tc := range map[string]struct {
		fields          string
		err             string
		lowest, highest int
	}{
		"nothing set":          {``, "", 0, 17},
		"own tiles":            {`,"mapTiles":"tiles/{z}/{x}/{y}.webp",` + area, "", 12, 17},
		"zoom levels":          {`,"mapMinZoom":10,"mapMaxZoom":18`, "", 10, 18},
		"few levels":           {`,"mapTiles":"t/{z}/{x}/{y}.png","mapMaxZoom":9`, "", 9, 9},
		"south above north":    {`,"mapArea":{"south":52.6,"west":13.4,"north":52.5,"east":13.5}`, "south must be less than north", 0, 0},
		"west beyond east":     {`,"mapArea":{"south":52.5,"west":13.5,"north":52.6,"east":13.4}`, "west must be less than east", 0, 0},
		"a side is missing":    {`,"mapArea":{"south":52.5,"west":13.4,"north":52.6}`, "west must be less than east", 0, 0},
		"beyond the map":       {`,"mapArea":{"south":52.5,"west":13.4,"north":89,"east":13.5}`, "south and north", 0, 0},
		"beyond the world":     {`,"mapArea":{"south":52.5,"west":13.4,"north":52.6,"east":190}`, "west and east", 0, 0},
		"unknown side":         {`,"mapArea":{"south":52.5,"west":13.4,"north":52.6,"east":13.5,"top":1}`, "mapArea.top", 0, 0},
		"zoom out of range":    {`,"mapMaxZoom":21`, `"mapMaxZoom": 21`, 0, 0},
		"zoom levels reversed": {`,"mapMinZoom":15,"mapMaxZoom":14`, "mapMinZoom", 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "instance.json"), []byte(`{"name":"x"`+tc.fields+`}`), 0o600); err != nil {
				t.Fatal(err)
			}

			inst, err := Load(dir)

			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("Load() error = %v, want one with %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if lowest, highest := inst.Config.MapZoom(); lowest != tc.lowest || highest != tc.highest {
				t.Errorf("MapZoom() = %d, %d, want %d, %d", lowest, highest, tc.lowest, tc.highest)
			}
		})
	}
}

func TestMapAreaContains(t *testing.T) {
	a := MapArea{South: 52.5, West: 13.4, North: 52.6, East: 13.5}
	for _, tc := range []struct {
		lat, lon float64
		want     bool
	}{{52.55, 13.45, true}, {52.5, 13.4, true}, {52.61, 13.45, false}, {52.55, 13.39, false}} {
		if got := a.Contains(tc.lat, tc.lon); got != tc.want {
			t.Errorf("Contains(%v, %v) = %t, want %t", tc.lat, tc.lon, got, tc.want)
		}
	}
}
