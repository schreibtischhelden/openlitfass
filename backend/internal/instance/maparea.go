package instance

import (
	"errors"
	"fmt"
)

// MapArea is Config.MapArea: the box, in degrees, that the maps of the site
// show and that the map tiles of the instance are rendered for.
type MapArea struct {
	South float64 `json:"south"`
	West  float64 `json:"west"`
	North float64 `json:"north"`
	East  float64 `json:"east"`
}

// maxMapLat is where the projection of the map tiles (Web Mercator) ends.
const maxMapLat = 85.0511

// MaxMapBorder is the highest number mapBorder takes, far above those of
// OpenStreetMap relations.
const MaxMapBorder = 1<<31 - 1

// MaxMapZoom is the highest zoom level the maps can have.
const MaxMapZoom = 20

func (a MapArea) validate() error {
	switch {
	case a.South < -maxMapLat || a.North > maxMapLat:
		return fmt.Errorf("south and north must be between -%v and %v", maxMapLat, maxMapLat)
	case a.West < -180 || a.East > 180:
		return errors.New("west and east must be between -180 and 180")
	case !(a.South < a.North):
		return errors.New("south must be less than north")
	case !(a.West < a.East):
		return errors.New("west must be less than east")
	}
	return nil
}

// Contains reports whether lat/lon lies in the area.
func (a MapArea) Contains(lat, lon float64) bool {
	return lat >= a.South && lat <= a.North && lon >= a.West && lon <= a.East
}

// Zoom levels of a map without mapMinZoom and mapMaxZoom. Tiles of one's own
// start at the level that shows a district; the workflow that renders them
// (example-instance/.github/workflows/render-map.yml) has the same defaults.
const (
	defaultMapMinZoom    = 0
	defaultOwnMapMinZoom = 12
	defaultMapMaxZoom    = 17
)

// MapZoom returns the lowest and the highest zoom level of the maps.
func (c Config) MapZoom() (lowest, highest int) {
	lowest, highest = defaultMapMinZoom, defaultMapMaxZoom
	if c.MapTiles != "" {
		lowest = defaultOwnMapMinZoom
	}
	if c.MapMaxZoom != nil {
		highest = *c.MapMaxZoom
	}
	if c.MapMinZoom != nil {
		lowest = *c.MapMinZoom
	}
	return min(lowest, highest), highest
}

// checkMap validates the map fields that only instance.json has.
func (c Config) checkMap() error {
	if c.MapArea != nil {
		if err := c.MapArea.validate(); err != nil {
			return fmt.Errorf(`"mapArea": %w`, err)
		}
	}
	if c.MapBorder < 0 || c.MapBorder > MaxMapBorder {
		return fmt.Errorf(`"mapBorder": %d is no number of an OpenStreetMap relation`, c.MapBorder)
	}
	for _, z := range []struct {
		key   string
		value *int
	}{{"mapMinZoom", c.MapMinZoom}, {"mapMaxZoom", c.MapMaxZoom}} {
		if z.value != nil && (*z.value < 0 || *z.value > MaxMapZoom) {
			return fmt.Errorf("%q: %d must be between 0 and %d", z.key, *z.value, MaxMapZoom)
		}
	}
	if c.MapMinZoom != nil && c.MapMaxZoom != nil && *c.MapMinZoom > *c.MapMaxZoom {
		return errors.New(`"mapMinZoom" must not be greater than "mapMaxZoom"`)
	}
	return nil
}
