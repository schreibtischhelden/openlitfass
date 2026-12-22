package app

import (
	"log"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
)

// sourceAreas maps source name -> "area" for the sources that set one.
func sourceAreas(inst instance.Instance) map[string]*config.Area {
	configs, _ := config.Load(inst.SourcesDir())
	areas := map[string]*config.Area{}
	for _, c := range configs {
		if c.Area != nil {
			areas[c.Name] = c.Area
		}
	}
	return areas
}

// loadAreaPlaces reads places.json for the area filter, only when a source
// sets "area". Without it, events count only with their own coordinates.
func loadAreaPlaces(inst instance.Instance, areas map[string]*config.Area, clk model.Clock) *places.File {
	if len(areas) == 0 {
		return nil
	}
	pl, err := places.Load(inst.Path(places.FileName), clk)
	if err != nil {
		log.Printf("warning: %s: %v (area filters use only the events' own coordinates)", places.FileName, err)
		return nil
	}
	return pl
}

// keepInArea drops the events outside area. An event's coordinates are its
// own location.lat/lng, else those of its place in pl (see
// places.File.PlaceFor); an event with neither is dropped too.
func keepInArea(name string, events []model.Event, area *config.Area, pl *places.File) []model.Event {
	if area == nil {
		return events
	}
	kept := events[:0:0]
	outside, unlocated := 0, 0
	for _, e := range events {
		lat, lng, ok := eventCoordinates(e, pl)
		switch {
		case !ok:
			unlocated++
		case !area.Contains(lat, lng):
			outside++
		default:
			kept = append(kept, e)
		}
	}
	if outside > 0 || unlocated > 0 {
		log.Printf("source %q: area kept %d event(s), dropped %d outside it and %d without coordinates", name, len(kept), outside, unlocated)
	}
	return kept
}

func eventCoordinates(e model.Event, pl *places.File) (lat, lng float64, ok bool) {
	if e.Location.Lat != nil && e.Location.Lng != nil {
		return *e.Location.Lat, *e.Location.Lng, true
	}
	if pl == nil {
		return 0, 0, false
	}
	if p, _ := pl.PlaceFor(e); p != nil && (p.Lat != 0 || p.Lon != 0) {
		return p.Lat, p.Lon, true
	}
	return 0, 0, false
}
