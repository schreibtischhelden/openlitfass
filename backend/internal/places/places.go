package places

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"strings"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/openinghours"
	"openlitfass/backend/internal/strictjson"
	"openlitfass/backend/internal/textclean"
)

// FileName is the places file in the instance directory.
const FileName = "places.json"

// Type is a kind of place in "types" of the places file: its display name
// and icon.
type Type struct {
	Name string   `json:"name"`
	Icon []string `json:"icon"`
}

// Place is one entry in "places" of the places file.
type Place struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Description  string   `json:"description,omitempty"`
	Address      string   `json:"address,omitempty"`
	Lat          float64  `json:"lat,omitempty"`
	Lon          float64  `json:"lon,omitempty"`
	URL          string   `json:"url,omitempty"`
	OpeningHours string   `json:"openingHours,omitempty"`
	Season       string   `json:"season,omitempty"`
	Match        []string `json:"match,omitempty"`
	// Features are what holds for the place as such; its events inherit
	// them (see Inherit).
	Features []string `json:"features,omitempty"`
	// Refs are further identifiers of the place, e.g. its id in another
	// directory ("vow:5809", "osm:way/20130679"). Sources refer to a place
	// by its id or one of these (model.Event.Place, see Lookup).
	Refs []string `json:"refs,omitempty"`
	// Hours are the opening hours in OpenStreetMap opening_hours syntax
	// (see openinghours.Parse), next to the free-text OpeningHours and Season.
	Hours string `json:"hours,omitempty"`
	// Origin gives the source of single details, keyed by their JSON
	// field name ("hours", "address", …; see originFields).
	Origin map[string]Origin `json:"origin,omitempty"`

	// Translations are the texts in further languages, by language ("en").
	// The site has them in data/translations.<language>.json.
	Translations map[string]Translation `json:"translations,omitempty"`

	// HoursRules are set by Load from Hours, HoursView (with the texts of a
	// language) by the site build, both for data/places.json; any value in
	// the instance file is replaced. They are kept apart from the fields an
	// instance writes, so that further information per field (such as
	// where a value comes from) can be added next to them later.
	HoursRules []openinghours.Rule   `json:"hoursRules,omitempty"`
	HoursView  []openinghours.Period `json:"hoursView,omitempty"`
	// HoursViews is HoursView in the further interface languages of the site.
	HoursViews map[string][]openinghours.Period `json:"hoursViews,omitempty"`

	// Set by Load: the folded match terms (see foldTerms), so that they are
	// not folded again for every event. nil in a Place made otherwise.
	folded []string
}

// Translation holds the texts of a place in a further language. An empty
// field has none: the text of the place stands for it. The name is no part of
// it, so that it matches signs, maps and the events of the place.
type Translation struct {
	Description  string `json:"description,omitempty"`
	OpeningHours string `json:"openingHours,omitempty"`
	Season       string `json:"season,omitempty"`
}

// File is the places file (places.json), as Load returns it.
type File struct {
	Types  []Type  `json:"types"`
	Places []Place `json:"places"`
	// PublicHolidays names the day list in <instance>/holidays.json whose
	// days are the public holidays (PH) of the opening hours.
	PublicHolidays string `json:"publicHolidays,omitempty"`
	// HolidayDates are those days (YYYY-MM-DD) in this and the next year,
	// set by the site build for data/places.json.
	HolidayDates []string `json:"holidayDates,omitempty"`

	byKey map[string]int // place id or ref -> index in Places, see Lookup
}

var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,80}$`)

// validLanguage is the shape of the languages of an instance.
var validLanguage = regexp.MustCompile(`^[a-z]{2,3}$`)

// Load reads and checks places.json. A missing file is not an error: it
// returns (nil, nil) and the instance simply has no places view. clk is
// "today" for the "checked" dates of the origins.
//
//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
func Load(path string, clk model.Clock) (*File, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := strictjson.Check(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	types := map[string]bool{}
	for _, t := range f.Types {
		if t.Name == "" || len(t.Icon) == 0 {
			return nil, fmt.Errorf("%s: every type needs a name and an icon", path)
		}
		types[t.Name] = true
	}
	ids := map[string]bool{}
	for i, p := range f.Places {
		switch {
		case !validID.MatchString(p.ID):
			return nil, fmt.Errorf("%s: place %d (%q): id %q must be lower-case letters, digits and hyphens", path, i+1, p.Name, p.ID)
		case ids[p.ID]:
			return nil, fmt.Errorf("%s: place id %q is used twice", path, p.ID)
		case strings.TrimSpace(p.Name) == "":
			return nil, fmt.Errorf("%s: place %q has no name", path, p.ID)
		case p.URL != "" && textclean.SafeURL(p.URL) == "":
			return nil, fmt.Errorf("%s: place %q: url must be a plain http(s) address without user information", path, p.ID)
		case !types[p.Type]:
			return nil, fmt.Errorf("%s: place %q: type %q is not one of the listed types", path, p.ID, p.Type)
		}
		for lang := range p.Translations {
			if !validLanguage.MatchString(lang) {
				return nil, fmt.Errorf(`%s: place %q: translations: want a language such as "en", got %q`, path, p.ID, lang)
			}
		}
		if err := checkFeatures(p.Features); err != nil {
			return nil, fmt.Errorf("%s: place %q: %w", path, p.ID, err)
		}
		ids[p.ID] = true
		pl := &f.Places[i]
		pl.folded = foldTerms(pl)
		if err := checkOrigin(p, clk); err != nil {
			return nil, fmt.Errorf("%s: place %q: %w", path, p.ID, err)
		}
		pl.HoursRules, pl.HoursView, pl.HoursViews = nil, nil, nil
		if strings.TrimSpace(pl.Hours) != "" {
			rules, err := openinghours.Parse(pl.Hours)
			if err != nil {
				return nil, fmt.Errorf("%s: place %q: hours: %w", path, p.ID, err)
			}
			if openinghours.HasPH(rules) && f.PublicHolidays == "" {
				return nil, fmt.Errorf(`%s: place %q: hours name public holidays (PH), but "publicHolidays" names no day list`, path, p.ID)
			}
			pl.HoursRules = rules
		}
	}
	f.HolidayDates = nil
	// A ref must lead to exactly one place, so it may not repeat another
	// ref or a place id.
	refs := map[string]string{}
	for _, p := range f.Places {
		for _, r := range p.Refs {
			switch {
			case strings.TrimSpace(r) != r || r == "":
				return nil, fmt.Errorf("%s: place %q: ref %q must not be empty or start or end with spaces", path, p.ID, r)
			case ids[r]:
				return nil, fmt.Errorf("%s: place %q: ref %q is the id of a place", path, p.ID, r)
			case refs[r] != "":
				return nil, fmt.Errorf("%s: ref %q is used by %q and %q", path, r, refs[r], p.ID)
			}
			refs[r] = p.ID
		}
	}
	f.index()
	return &f, nil
}

// index builds the lookup table for Lookup.
func (f *File) index() {
	f.byKey = make(map[string]int, len(f.Places))
	for i, p := range f.Places {
		f.byKey[p.ID] = i
		for _, r := range p.Refs {
			if _, taken := f.byKey[r]; !taken {
				f.byKey[r] = i
			}
		}
	}
}

// Lookup returns the place with id or ref key (exact, case-sensitive).
func (f *File) Lookup(key string) (*Place, bool) {
	if f.byKey == nil {
		f.index()
	}
	i, ok := f.byKey[strings.TrimSpace(key)]
	if !ok {
		return nil, false
	}
	return &f.Places[i], true
}

// PlaceFor returns the place an event belongs to: the one its Place
// reference names, else the first place whose match terms fit (see
// Matches), else nil. known is false when the event names a reference
// that no place has; the match terms decide then.
func (f *File) PlaceFor(e model.Event) (p *Place, known bool) {
	known = true
	if e.Place != "" {
		if p, ok := f.Lookup(e.Place); ok {
			return p, true
		}
		known = false
	}
	hay := foldLocation(e)
	for i := range f.Places {
		if f.Places[i].matches(hay) {
			return &f.Places[i], known
		}
	}
	return nil, known
}

// Assign sets PlaceID on every event (see PlaceFor) and returns the
// references that no place has, sorted and without repeats, so the caller
// can warn about them once each.
func (f *File) Assign(events []model.Event) (unknown []string) {
	seen := map[string]bool{}
	for i := range events {
		e := &events[i]
		e.PlaceID = ""
		p, known := f.PlaceFor(*e)
		if p != nil {
			e.PlaceID = p.ID
		}
		if !known && !seen[e.Place] {
			seen[e.Place] = true
			unknown = append(unknown, e.Place)
		}
	}
	sort.Strings(unknown)
	return unknown
}

// Matches reports whether an event takes place at p: one of p.Match (or,
// without Match, p.Name) occurs in the event's location name or address,
// compared without case, accents and with ß = ss. It is the fallback for
// events without a known Place reference (see PlaceFor).
func (p Place) Matches(e model.Event) bool {
	return p.matches(foldLocation(e))
}

// matches is Matches for a location already folded by foldLocation.
func (p *Place) matches(hay string) bool {
	terms := p.folded
	if terms == nil {
		terms = foldTerms(p)
	}
	for _, t := range terms {
		if strings.Contains(hay, t) {
			return true
		}
	}
	return false
}

// foldLocation is the text of an event that the match terms are searched in.
func foldLocation(e model.Event) string {
	return Fold(e.Location.Name + " " + e.Location.Address)
}

// foldTerms returns the folded match terms of p: p.Match or, without it,
// p.Name. Empty terms are left out; the result is never nil.
func foldTerms(p *Place) []string {
	terms := p.Match
	if len(terms) == 0 {
		terms = []string{p.Name}
	}
	folded := make([]string, 0, len(terms))
	for _, t := range terms {
		if t = Fold(t); t != "" {
			folded = append(folded, t)
		}
	}
	return folded
}

// foldReplacer removes the accents that occur in German and neighbouring
// languages (enough for place and venue names; no extra dependency).
var foldReplacer = strings.NewReplacer(
	"ä", "a", "ö", "o", "ü", "u", "ß", "ss",
	"á", "a", "à", "a", "â", "a", "å", "a", "ã", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ø", "o",
	"ú", "u", "ù", "u", "û", "u",
	"ç", "c", "č", "c", "ñ", "n", "ł", "l", "š", "s", "ž", "z",
)

// Fold lower-cases s, removes accents and turns ß into ss.
func Fold(s string) string {
	return foldReplacer.Replace(strings.ToLower(s))
}
