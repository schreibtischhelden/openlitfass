package app

import (
	"log/slog"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// sourceAreas maps source name -> "area" for the sources that set one.
func sourceAreas(configs []config.Source) map[string]*config.Area {
	areas := map[string]*config.Area{}
	for _, c := range configs {
		if c.Area != nil {
			areas[c.Name] = c.Area
		}
	}
	return areas
}

// keepInArea drops the events outside area. An event's coordinates are its
// those loc finds; an event without any is dropped too.
func keepInArea(name string, events []model.Event, area *config.Area, loc *locator, l *slog.Logger) []model.Event {
	if area == nil {
		return events
	}
	kept := events[:0:0]
	outside, unlocated := 0, 0
	for _, e := range events {
		lat, lng, _, ok := loc.coordinates(e)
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
		logging.OrDiscard(l).Info("area filter applied", slog.String("source", name), slog.Int("kept", len(kept)), slog.Int("outside", outside), slog.Int("without_coordinates", unlocated))
	}
	return kept
}
