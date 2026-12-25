package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/days"
	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/openinghours"
	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/writer"
)

// maxPlaceEvents caps the upcoming events listed on a static place page.
const maxPlaceEvents = 30

type staticPlace struct {
	places.Place
	translatedFields
	Page     string // file name inside the place directory
	TypeIcon []string
	MapURL   string
	Events   []staticEvent // upcoming events at this place
	More     int           // further events not listed
}

// EventCount is the number of upcoming events at the place.
func (p staticPlace) EventCount() int { return len(p.Events) + p.More }

// AddressLine is the address for a card, below the name.
func (p staticPlace) AddressLine() string { return addressWithoutName(p.Address, p.Name) }

type staticPlaceGroup struct {
	Type   string
	Places []staticPlace
}

// writePlaces writes data/places.json for the frontend. Without an instance
// places.json nothing is written and the app hides its places view. The clock
// decides the holiday years and checks the origins (see places.Load).
func (b *builder) writePlaces() (*places.File, error) {
	pl, err := places.Load(b.inst.Path(places.FileName), b.clk)
	if err != nil || pl == nil {
		return nil, err
	}
	// Found by fetch. Without them a place has no map, nothing worse.
	found, err := places.LoadCoordinates(b.inst.Path("data", places.CoordinatesFile))
	if err != nil {
		b.l.Warn("coordinates of places not usable", logging.Err(err))
	}
	pl.Apply(found)
	if pl.PublicHolidays != "" {
		// This and the next year: the site is rebuilt at least daily, and
		// "opens on …" looks a week ahead at most.
		y := b.clk.LocalNow().Year()
		pl.HolidayDates, err = days.HolidayDates(b.inst.HolidaysFile(), pl.PublicHolidays,
			time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(y+1, 12, 31, 0, 0, 0, 0, time.UTC))
		if err != nil {
			return nil, fmt.Errorf("%s: publicHolidays: %w", places.FileName, err)
		}
	}
	for i := range pl.Places {
		if p := &pl.Places[i]; len(p.HoursRules) > 0 {
			p.HoursView = openinghours.View(p.HoursRules, b.texts)
			for _, lang := range b.langs[1:] {
				if p.HoursViews == nil {
					p.HoursViews = map[string][]openinghours.Period{}
				}
				p.HoursViews[lang.Code] = openinghours.View(p.HoursRules, lang.texts)
			}
		}
	}
	for i := range pl.Places {
		// The texts of the places are in the language of the content.
		delete(pl.Places[i].Translations, langtag.Base(b.content))
	}
	public := *pl
	public.Places = slices.Clone(pl.Places)
	for i := range public.Places {
		public.Places[i].Translations = nil // see writeTranslations
	}
	if err := writeJSON(filepath.Join(b.out, "data", "places.json"), &public); err != nil {
		return nil, fmt.Errorf("write places.json: %w", err)
	}
	return pl, nil
}

// placePages renders index.html and <id>.html in the place directory (with
// OL_STATIC_PAGES). events are the upcoming events (loadStaticEvents).
//
//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
func (b *builder) placePages(pl *places.File, events []staticEvent) error {
	tmpl, err := b.template("place.html", "places.html", "layout.html")
	if err != nil || tmpl == nil {
		return err
	}
	placesDir := b.lang.Dirs.Places
	at := func(page string) *staticPage {
		p := b.staticPage(func(d Dirs) string { return d.Places + "/" + page })
		p.Section = "places"
		return p
	}
	dir := filepath.Join(b.dir(), placesDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	icons := make(map[string][]string, len(pl.Types))
	for _, t := range pl.Types {
		icons[t.Name] = t.Icon
	}
	all := make([]staticPlace, 0, len(pl.Places))
	for _, p := range pl.Places {
		fields := translatePlace(&p, b.lang.Code)
		sp := staticPlace{Place: p, translatedFields: fields, Page: p.ID + ".html", TypeIcon: icons[p.Type], MapURL: placeMapURL(p)}
		for _, e := range events {
			if e.PlaceID == p.ID {
				if len(sp.Events) < maxPlaceEvents {
					sp.Events = append(sp.Events, e)
				} else {
					sp.More++
				}
			}
		}
		// The overview in the language of the pages.
		if view, ok := p.HoursViews[b.lang.Code]; ok && b.lang.Prefix != "" {
			sp.HoursView = view
		}
		all = append(all, sp)
	}

	r := b.renderer()

	// List page, grouped by type in the order of types[].
	var groups []staticPlaceGroup
	for _, t := range pl.Types {
		g := staticPlaceGroup{Type: t.Name}
		for _, p := range all {
			if p.Type == t.Name {
				g.Places = append(g.Places, p)
			}
		}
		sortPlaces(g.Places)
		if len(g.Places) > 0 {
			groups = append(groups, g)
		}
	}
	lp := at("")
	lp.PageTitle = b.texts.T("place.heading") + " – " + lp.Name
	lp.MetaDesc = b.texts.T("backend.places.description") + " – " + lp.Name
	lp.Count = len(all)
	lp.PlaceGroups = groups
	if err := r.render(tmpl, "places.html", lp, filepath.Join(dir, "index.html")); err != nil {
		return fmt.Errorf("%s/index.html: %w", placesDir, err)
	}

	for i := range all {
		p := &all[i]
		pp := at(p.Page)
		pp.Place = p
		pp.PageTitle = p.Name + " – " + pp.Name
		pp.MetaDesc = truncate(firstNonEmpty(p.Description, b.texts.T("backend.place.summary", "type", p.Type, "name", pp.Name)), 160)
		pp.JSONLD = placeJSONLD(*p, pp.Canonical)
		if err := r.render(tmpl, "place.html", pp, filepath.Join(dir, p.Page)); err != nil {
			return fmt.Errorf("%s: %w", p.Page, err)
		}
	}
	b.l.Debug("place pages written", slog.Int("places", len(all)))
	return nil
}

// sortPlaces orders the places of a type as the app does: those with upcoming
// events first, then by name.
func sortPlaces(all []staticPlace) {
	slices.SortStableFunc(all, func(a, b staticPlace) int {
		if hasEvents := len(a.Events) > 0; hasEvents != (len(b.Events) > 0) {
			if hasEvents {
				return -1
			}
			return 1
		}
		return strings.Compare(model.NormalizeTitle(a.Name), model.NormalizeTitle(b.Name))
	})
}

// addressWithoutName is the address without the name of the place in front,
// which some sources repeat there (as in web/js/lib/format.js).
func addressWithoutName(address, name string) string {
	address, name = strings.TrimSpace(address), strings.TrimSpace(name)
	first, rest, _ := strings.Cut(address, ",")
	if name != "" && strings.EqualFold(address, name) {
		return ""
	}
	if name != "" && strings.EqualFold(first, name) {
		return strings.TrimSpace(rest)
	}
	return address
}

// setPlace sets what the page says about where the event is: its own details,
// else those of p, the place it belongs to (nil for none).
func (e *staticEvent) setPlace(p *places.Place) {
	name, address := e.Location.Name, e.Location.Address
	if p != nil {
		name, address = firstNonEmpty(name, p.Name), firstNonEmpty(address, p.Address)
		e.PlacePage = p.ID + ".html"
	}
	e.PlaceName, e.Address = name, addressWithoutName(address, name)
}

// placeMapURL links to OpenStreetMap: at the coordinates if known, else a
// search for the address or name.
func placeMapURL(p places.Place) string {
	if p.Lat != 0 || p.Lon != 0 {
		lat := strconv.FormatFloat(p.Lat, 'f', 6, 64)
		lon := strconv.FormatFloat(p.Lon, 'f', 6, 64)
		return "https://www.openstreetmap.org/?mlat=" + lat + "&mlon=" + lon + "#map=17/" + lat + "/" + lon
	}
	return "https://www.openstreetmap.org/search?query=" + urlQueryEscape(firstNonEmpty(p.Address, p.Name))
}

// withPlaces gives the events the details of their place (see assignPlaces)
// that they lack, so that their static page can show the map snippet too (the
// app does the same).
func withPlaces(events []staticEvent, pl *places.File) {
	if pl == nil {
		return
	}
	for i := range events {
		e := &events[i]
		if e.PlaceID == "" {
			continue
		}
		p, ok := pl.Lookup(e.PlaceID)
		if !ok {
			continue
		}
		e.setPlace(p)
		if (e.Lat == nil || e.Lon == nil) && (p.Lat != 0 || p.Lon != 0) {
			lat, lon := p.Lat, p.Lon
			e.Lat, e.Lon = &lat, &lon
		}
	}
}

// assignPlaces resolves the place of every event (places.File.Assign): in
// the built data/events.json, which the app reads, and in events, the
// upcoming events for the static pages. References that no place has are
// logged once each; those events fall back to the match terms.
func assignPlaces(out string, pl *places.File, events []staticEvent, l *slog.Logger) error {
	if pl == nil {
		return nil
	}
	path := filepath.Join(out, "data", "events.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var o writer.Output
	if err := json.Unmarshal(data, &o); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	for _, ref := range pl.Assign(o.Events) {
		l.Warn("place reference matches no place, using the match terms", logging.Text("place", ref), slog.String("file", places.FileName))
	}
	if err := writeJSON(path, o); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	// events were read from the same file: take over the places resolved
	// above instead of matching a second time.
	placeIDs := make(map[string]string, len(o.Events))
	for _, e := range o.Events {
		placeIDs[e.ID] = e.PlaceID
	}
	for i := range events {
		events[i].PlaceID = placeIDs[events[i].ID]
	}
	return nil
}
