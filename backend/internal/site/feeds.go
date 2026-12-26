package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"openlitfass/backend/internal/ics"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/writer"
)

// FeedsDir is the directory of the calendar feeds: build-site writes
// iCalendar files that calendar apps can subscribe to (webcal://), and one
// file per event for the button "Add to calendar" of the app:
//
//	feeds/all.ics               every upcoming event
//	feeds/category/<slug>.ics   one per category in categories.json
//	                            (a group includes its members)
//	feeds/place/<place-id>.ics  one per place in places.json
//	feeds/event/<id>.ics        a single event
//
// A further language has the same files below its directory (en/feeds/...),
// with its own texts, when events have texts in it (languageFeeds). Without
// them its pages link the feeds above.
//
// Every category and place gets a feed, an empty one too, so a subscribed
// feed does not turn into an error while nothing is on. data/site.json
// lists the feeds for the app (feedIndex).
const FeedsDir = "feeds"

// formerFeedsDir is where the same files were up to v0.16.0-rc.4. They are
// written there as well: a calendar that subscribed to one asks for it for
// years, and does not follow a redirect page.
const formerFeedsDir = "kalender"

// formerFeeds has the former name of each part of FeedsDir.
var formerFeeds = strings.NewReplacer(
	FeedsDir+"/all.ics", formerFeedsDir+"/alle.ics",
	FeedsDir+"/category/", formerFeedsDir+"/kategorie/",
	FeedsDir+"/place/", formerFeedsDir+"/ort/",
	FeedsDir+"/event/", formerFeedsDir+"/termin/",
)

// feedIndex is "feeds" in data/site.json. Paths are relative to the site
// root.
type feedIndex struct {
	All        string            `json:"all"`
	Categories map[string]string `json:"categories,omitempty"` // category name -> path
	Places     string            `json:"places,omitempty"`     // directory, + <place-id>.ics
	Events     string            `json:"events"`               // directory, + <event-id>.ics
}

// languageFeeds writes the feeds of every further language that has translated
// events and returns them by language.
func (b *builder) languageFeeds(pl *places.File) (map[string]*feedIndex, error) {
	all := map[string]*feedIndex{}
	for _, lang := range b.langs[1:] {
		lb := b.in(lang)
		translated, err := lb.hasTranslatedEvents()
		if err != nil {
			return nil, err
		}
		if !translated {
			continue
		}
		idx, err := lb.feeds(pl)
		if err != nil {
			return nil, fmt.Errorf("language %s: %w", lang.Code, err)
		}
		if idx != nil {
			all[lang.Code] = idx
		}
	}
	return all, nil
}

// hasTranslatedEvents reports whether an event has a text in the language of b.
func (b *builder) hasTranslatedEvents() (bool, error) {
	events, err := writer.LoadPrevious(b.inst.EventsOutput())
	if err != nil {
		return false, fmt.Errorf("load events: %w", err)
	}
	texts, err := writer.ReadTranslations(b.inst.DataDir(), b.lang.Code)
	if err != nil {
		return false, err
	}
	return len(b.otherTexts(events, b.lang.Code, texts.Events)) > 0, nil
}

// feeds writes the calendar files of the language of b into out. It reads the
// events from out/data/events.json, after assignPlaces has set their places. No
// events.json (an instance that has never fetched) means no feeds.
//
//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
func (b *builder) feeds(pl *places.File) (*feedIndex, error) {
	data, err := os.ReadFile(filepath.Join(b.out, "data", "events.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var o writer.Output
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, fmt.Errorf("read events.json: %w", err)
	}
	today := b.clk.Today()
	var events []model.Event
	for _, e := range o.Events {
		if e.Date >= today {
			events = append(events, e)
		}
	}
	// The feeds of the default language keep the texts as the sources have them.
	further := b.lang.Prefix != ""
	if further {
		if err := writer.LoadTranslations(b.inst.DataDir(), events, []string{b.lang.Code}); err != nil {
			return nil, fmt.Errorf("load translations: %w", err)
		}
		for i := range events {
			b.translateEvent(&events[i])
		}
	}
	stamp := o.GeneratedAt
	if stamp.IsZero() {
		stamp = b.clk.Now()
	}

	c := b.inst.Config.In(b.lang.Tag)
	base := ics.Calendar{
		Description: c.Description,
		Host:        feedHost(c.BaseURL),
		SiteURL:     b.siteURL(),
		Location:    b.clk.Loc,
		Stamp:       stamp,
		Texts:       b.texts,
		Zones:       &ics.ZoneCache{},
	}
	write := func(rel string, cal ics.Calendar) error {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		content := ics.Render(cal)
		names := []string{rel}
		if !further { // nobody subscribed to a former address of a language
			names = append(names, formerFeeds.Replace(rel))
		}
		for _, name := range names {
			path := filepath.Join(b.out, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, content, 0o644); err != nil {
				return err
			}
		}
		return nil
	}
	feed := func(name string, evs []model.Event) ics.Calendar {
		cal := base
		cal.Name, cal.Collapse, cal.Events = name, true, evs
		return cal
	}

	dir := b.lang.Prefix + FeedsDir
	idx := &feedIndex{All: dir + "/all.ics", Events: dir + "/event/"}
	if err := write(idx.All, feed(c.Name, events)); err != nil {
		return nil, err
	}

	cats, err := readCategories(b.out)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, cat := range cats {
		slug := uniqueSlug(categorySlug(cat.Name), used)
		if slug == "" {
			continue
		}
		var evs []model.Event
		for _, e := range events {
			if e.Category == cat.Name || (e.Category != "" && groupOf(cats, e.Category) == cat.Name) {
				evs = append(evs, e)
			}
		}
		rel := dir + "/category/" + slug + ".ics"
		if err := write(rel, feed(c.Name+" – "+cat.Name, evs)); err != nil {
			return nil, err
		}
		if idx.Categories == nil {
			idx.Categories = map[string]string{}
		}
		idx.Categories[cat.Name] = rel
	}

	if pl != nil && len(pl.Places) > 0 {
		idx.Places = dir + "/place/"
		for _, p := range pl.Places {
			if !model.UsableID(p.ID) {
				continue
			}
			var evs []model.Event
			for _, e := range events {
				if e.PlaceID == p.ID {
					evs = append(evs, e)
				}
			}
			if err := write(idx.Places+p.ID+".ics", feed(c.Name+" – "+p.Name, evs)); err != nil {
				return nil, err
			}
		}
	}

	for _, e := range events {
		if !model.UsableID(e.ID) {
			continue
		}
		cal := base
		cal.Description, cal.Events = "", []model.Event{e}
		if err := write(idx.Events+e.ID+".ics", cal); err != nil {
			return nil, err
		}
	}
	return idx, nil
}

func readCategories(out string) ([]categoryEntry, error) {
	data, err := os.ReadFile(filepath.Join(out, "data", "categories.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var co writer.CategoriesOutput
	if err := json.Unmarshal(data, &co); err != nil {
		return nil, fmt.Errorf("read categories.json: %w", err)
	}
	cats := make([]categoryEntry, len(co.Categories))
	for i, c := range co.Categories {
		cats[i] = categoryEntry{Name: c.Name, Group: c.Group}
	}
	return cats, nil
}

type categoryEntry struct{ Name, Group string }

func groupOf(cats []categoryEntry, name string) string {
	for _, c := range cats {
		if c.Name == name {
			return c.Group
		}
	}
	return ""
}

// categorySlug is the file name of a category feed: "Natur & Umwelt" ->
// "natur-umwelt".
func categorySlug(name string) string {
	return strings.ReplaceAll(model.NormalizeTitle(name), " ", "-")
}

func uniqueSlug(slug string, used map[string]bool) string {
	if slug == "" {
		return ""
	}
	s := slug
	for n := 2; used[s]; n++ {
		s = slug + "-" + strconv.Itoa(n)
	}
	used[s] = true
	return s
}

// feedHost is the domain in every UID: the site's host, else a fixed name.
func feedHost(baseURL string) string {
	if u, err := url.Parse(baseURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "openlitfass"
}
