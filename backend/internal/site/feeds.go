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
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/writer"
)

// FeedsDir is the directory of the calendar feeds: build-site writes
// iCalendar files that calendar apps can subscribe to (webcal://), and one
// file per event for the app's "In Kalender" button:
//
//	kalender/alle.ics               every upcoming event
//	kalender/kategorie/<slug>.ics   one per category in categories.json
//	                                (a group includes its members)
//	kalender/ort/<place-id>.ics     one per place in places.json
//	kalender/termin/<id>.ics        a single event
//
// Every category and place gets a feed, an empty one too, so a subscribed
// feed does not turn into an error while nothing is on. data/site.json
// lists the feeds for the app (feedIndex).
const FeedsDir = "kalender"

// feedIndex is "feeds" in data/site.json. Paths are relative to the site
// root.
type feedIndex struct {
	All        string            `json:"all"`
	Categories map[string]string `json:"categories,omitempty"` // category name -> path
	Places     string            `json:"places,omitempty"`     // directory, + <place-id>.ics
	Events     string            `json:"events"`               // directory, + <event-id>.ics
}

// buildFeeds writes the calendar files into out. It reads the events from
// out/data/events.json, after assignPlaces has set their places. No
// events.json (an instance that has never fetched) means no feeds.
//
//nolint:funlen,gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func buildFeeds(inst instance.Instance, out string, pl *places.File, clk model.Clock) (*feedIndex, error) {
	data, err := os.ReadFile(filepath.Join(out, "data", "events.json"))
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
	today := clk.Today()
	var events []model.Event
	for _, e := range o.Events {
		if e.Date >= today {
			events = append(events, e)
		}
	}
	stamp := o.GeneratedAt
	if stamp.IsZero() {
		stamp = clk.Now()
	}

	c := inst.Config
	siteURL := strings.TrimRight(c.BaseURL, "/")
	base := ics.Calendar{
		Description: c.Description,
		Host:        feedHost(c.BaseURL),
		SiteURL:     siteURL,
		Location:    clk.Loc,
		Stamp:       stamp,
		Zones:       &ics.ZoneCache{},
	}
	write := func(rel string, cal ics.Calendar) error {
		path := filepath.Join(out, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, ics.Render(cal), 0o644)
	}
	feed := func(name string, evs []model.Event) ics.Calendar {
		cal := base
		cal.Name, cal.Collapse, cal.Events = name, true, evs
		return cal
	}

	idx := &feedIndex{All: FeedsDir + "/alle.ics", Events: FeedsDir + "/termin/"}
	if err := write(idx.All, feed(c.Name, events)); err != nil {
		return nil, err
	}

	cats, err := readCategories(out)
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
		rel := FeedsDir + "/kategorie/" + slug + ".ics"
		if err := write(rel, feed(c.Name+" – "+cat.Name, evs)); err != nil {
			return nil, err
		}
		if idx.Categories == nil {
			idx.Categories = map[string]string{}
		}
		idx.Categories[cat.Name] = rel
	}

	if pl != nil && len(pl.Places) > 0 {
		idx.Places = FeedsDir + "/ort/"
		for _, p := range pl.Places {
			if !validPageID.MatchString(p.ID) {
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
		if !validPageID.MatchString(e.ID) {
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
