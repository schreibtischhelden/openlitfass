package app

import (
	"errors"
	"log/slog"
	"maps"
	"slices"

	"openlitfass/backend/internal/addresses"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
)

// locator finds the coordinates of events: their own, else those of their
// place, else those of their address in the address index.
type locator struct {
	index  *addresses.Index // nil: addresses are not looked up
	places *places.File     // nil: no places
	// found are the coordinates looked up for places without any.
	found map[string]places.Coordinates
	// several are the addresses that lead to different places.
	several map[string]bool
}

// newLocator loads what the run needs to find coordinates. Neither file is
// needed for a run: without them fewer events have a point on the map.
func (f *fetchRun) newLocator() *locator {
	loc := &locator{}
	var err error
	if loc.index, err = addresses.Load(f.inst.AddressIndex()); err != nil {
		f.l.Warn("address index not usable, addresses get no coordinates", logging.Err(err))
	} else if loc.index == nil && f.inst.Config.MapArea != nil {
		f.l.Info("no address index, addresses get no coordinates", slog.String("file", f.inst.AddressIndex()))
	}
	if loc.index == nil && len(f.areas) == 0 {
		return loc // nothing would use the places
	}
	if loc.places, err = places.Load(f.inst.Path(places.FileName), f.clk); err != nil {
		f.l.Error("places file not usable, events do not get the coordinates of their place", slog.String("file", places.FileName), logging.Err(err))
		loc.places = nil
	}
	if loc.index != nil && loc.places != nil {
		loc.found = loc.places.Locate(loc.find)
	}
	return loc
}

func (loc *locator) find(address string) (lat, lon float64, ok bool) {
	p, err := loc.index.Find(address)
	if errors.Is(err, addresses.ErrSeveral) {
		if loc.several == nil {
			loc.several = map[string]bool{}
		}
		loc.several[address] = true
	}
	return p[0], p[1], err == nil
}

// coordinates returns those of e. looked says they come from the index, for
// the address of the event itself.
func (loc *locator) coordinates(e model.Event) (lat, lng float64, looked, ok bool) {
	if e.Location.Lat != nil && e.Location.Lng != nil {
		return *e.Location.Lat, *e.Location.Lng, false, true
	}
	if loc.places != nil {
		if p, _ := loc.places.PlaceFor(e); p != nil && (p.Lat != 0 || p.Lon != 0) {
			return p.Lat, p.Lon, false, true
		}
	}
	lat, lng, ok = loc.find(e.Location.Address)
	return lat, lng, true, ok
}

// locateEvents writes the coordinates looked up for the addresses of events
// into them. Events at a place with coordinates need none of their own.
func (loc *locator) locateEvents(events []model.Event, l *slog.Logger) {
	if loc.index == nil {
		return
	}
	located, unknown := 0, 0
	for i := range events {
		lat, lng, looked, ok := loc.coordinates(events[i])
		switch {
		case !ok && events[i].Location.Address != "":
			unknown++
		case ok && looked:
			located++
			events[i].Location.Lat, events[i].Location.Lng = &lat, &lng
		}
	}
	l.Info("addresses looked up", slog.Int("events", located), slog.Int("places", len(loc.found)), slog.Int("events_without_match", unknown))
	if len(loc.several) > 0 {
		l.Info("addresses match several places, they get no coordinates; a postcode or a house number may help", slog.Any("addresses", slices.Sorted(maps.Keys(loc.several))))
	}
}

// writePlaces stores the coordinates found for places, for build-site.
// Without an index those of the last run stay.
func (loc *locator) writePlaces(path string, l *slog.Logger) {
	if loc.index == nil || loc.places == nil {
		return
	}
	if err := places.WriteCoordinates(path, loc.found); err != nil {
		l.Warn("coordinates of places not written", logging.Err(err))
	}
}
