package mapping

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// FieldRule describes how to pull one Event field out of a generic item (a
// map[string]interface{} for JSON sources, or the tag-name map built from an
// RSS <item> — see sources/generic_rss.go).
type FieldRule struct {
	// Path is a dot-notation path into the item, e.g. "location.title" or
	// "tags.0". Empty + no Default means "no value".
	Path string `json:"path,omitempty"`
	// Regex, if set, is applied to the string resolved via Path. The named
	// group "value" is used if present, otherwise the first capture group,
	// otherwise the whole match. Useful for pulling e.g. a time out of free
	// text ("Einlass 18:00, Beginn 19:00" -> `Beginn (?P<value>\d{2}:\d{2})`).
	Regex string `json:"regex,omitempty"`
	// Format is a Go reference time layout (or a friendly alias: "RFC3339",
	// "RFC1123Z", "RFC1123") used to parse the resolved string as a
	// time.Time. Only relevant for the Start/End fields of Rules.
	Format string `json:"format,omitempty"`
	// Default is used verbatim when Path resolves to nothing/empty.
	Default string `json:"default,omitempty"`
	// Template combines several values into one, as an alternative to
	// Path: every {dot.path} is replaced by its resolved value, e.g.
	// "{venue.address}, {venue.zip} {venue.city}". Separators next to
	// empty values are tidied up ("Musterstraße 1, , Musterstadt" can't happen).
	Template string `json:"template,omitempty"`

	// re is Regex compiled by Rules.Compile.
	re *regexp.Regexp
}

var placeholderRe = regexp.MustCompile(`\{([^{}]+)\}`)

func (r FieldRule) resolveString(item interface{}) string {
	s := ""
	if r.Path != "" {
		s = String(item, r.Path)
	} else if r.Template != "" {
		s = renderTemplate(item, r.Template)
	}
	if r.re != nil && s != "" {
		s = RegexValue(r.re, s)
	}
	if s == "" {
		s = r.Default
	}
	return s
}

// RegexValue applies re to s and returns, in this order:
//   - the named group "value", if re has one;
//   - all non-empty capture groups joined by a space - so alternatives
//     work ("(\d+)\s*€|Eintritt (frei)" gives "27" or "frei") and parts
//     from different places can be combined ("(\d+\.\d+\.\d+).*?(\d+) Uhr"
//     on "{title} {content}" gives "21.11.26 20");
//   - the whole match, if re has no groups;
//   - "" if re doesn't match.
func RegexValue(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	if idx := re.SubexpIndex("value"); idx > 0 {
		return m[idx]
	}
	if len(m) == 1 {
		return m[0]
	}
	var parts []string
	for _, g := range m[1:] {
		if g = strings.TrimSpace(g); g != "" {
			parts = append(parts, g)
		}
	}
	return strings.Join(parts, " ")
}

// resolveTimeClock parses the resolved string with Format. Format may list
// several layouts separated by "|" (tried in order, e.g.
// "2 Jan 2006 15:04|2 Jan 2006"); hasClock reports whether the layout that
// matched contains a time of day - if not, the event is all-day.
//
// German and English month names and abbreviations ("Nov.", "März", "December")
// become the short English ones when a layout uses month names, whether it says
// "Jan" or "January". A string without zone is wall-clock time in clk.Loc; one
// without a year gets its year from clk (see inferYear).
func (r FieldRule) resolveTimeClock(item interface{}, clk model.Clock) (t time.Time, hasClock bool, ok bool) {
	s := strings.TrimSpace(r.resolveString(item))
	if s == "" {
		return time.Time{}, false, false
	}
	for _, name := range strings.Split(r.Format, "|") {
		layout := resolveLayout(strings.TrimSpace(name))
		in := s
		if strings.Contains(layout, "Jan") {
			layout = strings.ReplaceAll(layout, "January", "Jan")
			in = shortMonths(in)
		}
		// ParseInLocation: if s carries an explicit offset/zone matching the
		// layout (e.g. RFC3339 with "Z" or "+02:00"), that wins; otherwise s
		// is interpreted as instance-local time (clk.Loc). Covers both
		// "source gives UTC/offset timestamps" and "source gives naive local
		// strings".
		if t, err := time.ParseInLocation(layout, in, clk.Loc); err == nil {
			if !strings.Contains(layout, "2006") && !strings.Contains(layout, "06") {
				t = inferYear(t, clk.LocalNow())
			}
			return t, layoutHasClock(layout), true
		}
	}
	return time.Time{}, false, false
}

// inferYear completes a date parsed without a year ("FR | 20.11."): event
// listings only show upcoming dates, so it's this year unless that lies
// more than a month in the past - then it's next year (a December page
// listing "12.01." means January of the next year). now is in the
// instance zone.
func inferYear(t, now time.Time) time.Time {
	y := now.Year()
	d := time.Date(y, t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, now.Location())
	if d.Before(now.AddDate(0, -1, 0)) {
		d = d.AddDate(1, 0, 0)
	}
	return d
}

func layoutHasClock(layout string) bool {
	return strings.Contains(layout, "15") || strings.Contains(layout, "03") ||
		strings.Contains(layout, "3:04") || strings.Contains(layout, ":04")
}

// monthPattern matches the names in monthNames, the longer of two first.
const monthPattern = `january|januar|jänner|jan|february|februar|feb|march|märz|maerz|mär|mrz|mar|april|apr|mai|may|june|juni|jun|july|juli|jul|august|aug|september|sept|sep|october|oktober|oct|okt|november|nov|december|dezember|dec|dez`

var monthRe = regexp.MustCompile(`(?i)\b(` + monthPattern + `)\b\.?`)

var monthNames = map[string]string{
	"january": "Jan", "januar": "Jan", "jänner": "Jan", "jan": "Jan",
	"february": "Feb", "februar": "Feb", "feb": "Feb",
	"march": "Mar", "mar": "Mar", "märz": "Mar", "maerz": "Mar", "mär": "Mar", "mrz": "Mar",
	"april": "Apr", "apr": "Apr", "mai": "May", "may": "May",
	"june": "Jun", "juni": "Jun", "jun": "Jun", "july": "Jul", "juli": "Jul", "jul": "Jul",
	"august": "Aug", "aug": "Aug",
	"september": "Sep", "sept": "Sep", "sep": "Sep",
	"october": "Oct", "oct": "Oct", "oktober": "Oct", "okt": "Oct",
	"november": "Nov", "nov": "Nov",
	"december": "Dec", "dec": "Dec", "dezember": "Dec", "dez": "Dec",
}

func shortMonths(s string) string {
	return monthRe.ReplaceAllStringFunc(s, func(m string) string {
		key := strings.ToLower(strings.TrimSuffix(m, "."))
		if en, ok := monthNames[key]; ok {
			return en
		}
		return m
	})
}

var (
	emptySepRe   = regexp.MustCompile(`\s*,(\s*,)+`)
	multiSpaceRe = regexp.MustCompile(`\s{2,}`)
)

func renderTemplate(item interface{}, tmpl string) string {
	// {a|b|c}: the first of these paths with a non-empty value.
	s := placeholderRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		for _, p := range strings.Split(m[1:len(m)-1], "|") {
			if v := strings.TrimSpace(String(item, strings.TrimSpace(p))); v != "" {
				return v
			}
		}
		return ""
	})
	s = multiSpaceRe.ReplaceAllString(s, " ")
	s = emptySepRe.ReplaceAllString(s, ",")
	s = strings.ReplaceAll(s, " ,", ",")
	return strings.Trim(s, " ,")
}

func resolveLayout(name string) string {
	switch name {
	case "", "RFC3339":
		return time.RFC3339
	case "RFC1123Z":
		return time.RFC1123Z
	case "RFC1123":
		return time.RFC1123
	default:
		return name
	}
}

// BoolRule maps a source's representation of a cross-cutting attribute
// (ticketRequired, registrationRequired, familyFriendly - see
// model.Event) onto a plain bool. Unlike FieldRule there's no Regex/Format:
// these fields are already boolean at the source, or absent.
type BoolRule struct {
	// Path resolves the value via mapping.Bool (true/false, "true"/"false",
	// or a non-zero number all count as true). Empty Path means "this
	// source doesn't say" - resolves to false, not an error.
	Path string `json:"path,omitempty"`
	// Equals, if set, makes the rule true when the resolved value equals one
	// of these "|"-separated strings (case-insensitive) instead of being
	// read as a boolean - e.g. {"path": "status", "equals": "cancelled|canceled"}.
	Equals string `json:"equals,omitempty"`
}

func (r BoolRule) resolve(item interface{}) bool {
	if r.Path == "" {
		return false
	}
	if r.Equals != "" {
		v := strings.TrimSpace(String(item, r.Path))
		for _, want := range strings.Split(r.Equals, "|") {
			if v != "" && strings.EqualFold(v, strings.TrimSpace(want)) {
				return true
			}
		}
		return false
	}
	return Bool(item, r.Path)
}

// Rules declare, per source, how to translate one generic item into
// a model.Event.
//
// Events over several days (exhibitions) get their last day from DateRange,
// EndDate or an End on a later day (see LastDay); the sources then make one
// event per day of them.
//
// For timing, either:
//   - set Start (with Format) and optionally End, for sources that give a
//     single parseable timestamp — this is the recommended path, since it
//     goes through model.Clock.LocalParts and always produces correctly
//     zoned Date/StartTime/EndTime; or
//   - set Date/StartTime/EndTime directly for sources that already hand you
//     those exact strings (they're used as-is/regex-extracted, not
//     reformatted, so they must already match YYYY-MM-DD / HH:MM).
type Rules struct {
	SourceID    FieldRule `json:"sourceId"`
	Title       FieldRule `json:"title"`
	Description FieldRule `json:"description"`
	Category    FieldRule `json:"category"`
	Organizer   FieldRule `json:"organizer"`
	URL         FieldRule `json:"url"`
	// Image resolves the URL of the event's image, e.g. {"path": "image.url"}
	// for JSON or {"path": "enclosure@url"} for an RSS enclosure. Only kept
	// when the source sets "images": true.
	Image           FieldRule `json:"image"`
	LocationName    FieldRule `json:"locationName"`
	LocationAddress FieldRule `json:"locationAddress"`
	// LocationLat and LocationLng resolve the venue's coordinates in decimal
	// degrees (a JSON number or a string with a decimal point, e.g.
	// {"path": "venue.geo.lat"}), used by the area filter. Only kept as a
	// pair within -90..90 / -180..180 and not 0,0 - like iCal GEO.
	LocationLat FieldRule `json:"locationLat"`
	LocationLng FieldRule `json:"locationLng"`
	// PlaceRef resolves the event's place reference (see model.Event.Place),
	// for sources with several venues, e.g. {"template": "beispielkino:{venue.id}"}
	// matched against the refs in places.json.
	PlaceRef FieldRule `json:"placeRef"`

	Start FieldRule `json:"start"`
	End   FieldRule `json:"end"`

	Date      FieldRule `json:"date"`
	StartTime FieldRule `json:"startTime"`
	EndTime   FieldRule `json:"endTime"`

	// DateRange resolves a value holding "start – end" (or a single date),
	// see ParseDateRange. A match sets Date, over Start and Date.
	// Duration is how long the event lasts ("108", "108 min", "1:48",
	// "PT1H48M"), used only without an end time.
	Duration FieldRule `json:"duration"`

	DateRange FieldRule `json:"dateRange"`
	// EndDate resolves the last day of an event starting on Date or Start.
	// Without format it is read like DateRange (ISO or German).
	EndDate FieldRule `json:"endDate"`
	// Hours resolves the event's own opening hours in OpenStreetMap
	// opening_hours syntax, used for events over several days.
	Hours FieldRule `json:"hours"`

	Price PriceRule `json:"price"`

	// Cross-cutting attributes (see model.Event doc comment) - all optional,
	// default to false when unset or when Path doesn't resolve.
	TicketRequired       BoolRule `json:"ticketRequired"`
	RegistrationRequired BoolRule `json:"registrationRequired"`
	FamilyFriendly       BoolRule `json:"familyFriendly"`
	// Cancelled marks events the source reports as called off (see
	// model.Event.Cancelled), e.g. {"path": "status", "equals": "cancelled"}.
	Cancelled BoolRule `json:"cancelled"`
	// Postponed marks events the source reports as moved to another date,
	// e.g. {"path": "status", "equals": "verschoben"}. A postponed event is
	// also cancelled for this date (see model.Event.Postponed).
	Postponed BoolRule `json:"postponed"`
	// SoldOut marks events the source reports as sold out (see
	// model.Event.SoldOut), e.g. {"path": "status", "equals": "ausverkauft"}.
	SoldOut BoolRule `json:"soldOut"`
}

// BuildEvent applies m to a single generic item (an unmarshalled JSON node,
// or the tag-name map built from an RSS <item>) and produces a model.Event.
// sourceName becomes Event.Source.Name and feeds the stable id derivation.
// clk gives the instance zone and the time taken as now (LastSeen, dates
// without a year).
//
// Text fields are run through textclean.CleanText/CleanMultiline (HTML tags and
// entities, soft hyphens, whitespace) - feeds and CMS APIs routinely ship
// HTML where the event model expects plain text. URL and Image are kept only
// as absolute http(s) URLs (URL also as a mailto address), see
// textclean.SafeURL and textclean.SafeLinkOrMailto.
func BuildEvent(item interface{}, m *Rules, sourceName string, clk model.Clock) model.Event {
	ev := model.Event{
		Title:       textclean.CleanText(m.Title.resolveString(item)),
		Description: textclean.CleanMultiline(m.Description.resolveString(item)),
		Category:    textclean.CleanText(m.Category.resolveString(item)),
		Organizer:   textclean.CleanText(m.Organizer.resolveString(item)),
		URL:         textclean.SafeLinkOrMailto(m.URL.resolveString(item)),
		Image:       textclean.SafeURL(m.Image.resolveString(item)),
		Location: model.Location{
			Name:    textclean.CleanText(m.LocationName.resolveString(item)),
			Address: textclean.CleanText(m.LocationAddress.resolveString(item)),
		},
		Place:                strings.TrimSpace(m.PlaceRef.resolveString(item)),
		Price:                m.Price.resolve(item),
		TicketRequired:       m.TicketRequired.resolve(item),
		RegistrationRequired: m.RegistrationRequired.resolve(item),
		FamilyFriendly:       m.FamilyFriendly.resolve(item),
		Cancelled:            m.Cancelled.resolve(item) || m.Postponed.resolve(item),
		Postponed:            m.Postponed.resolve(item),
		SoldOut:              m.SoldOut.resolve(item),
		Source: model.SourceRef{
			Name:     sourceName,
			SourceID: m.SourceID.resolveString(item),
		},
		LastSeen: clk.Now().UTC(),
	}

	ev.DurationText = textclean.CleanText(m.Duration.resolveString(item))

	if lat, lng, ok := resolveCoords(item, m.LocationLat, m.LocationLng); ok {
		ev.Location.Lat, ev.Location.Lng = &lat, &lng
	}

	if start, hasClock, ok := m.Start.resolveTimeClock(item, clk); ok {
		date, startTime := clk.LocalParts(start)
		ev.Date = date
		if hasClock { // a date-only layout matched: all-day event
			ev.StartTime = startTime
			if end, endClock, ok := m.End.resolveTimeClock(item, clk); ok && endClock && end.After(start) {
				endDate, endTime := clk.LocalParts(end)
				ev.EndTime = model.EndClock(date, startTime, endDate, endTime)
			}
		}
	} else {
		ev.Date = m.Date.resolveString(item)
		ev.StartTime = m.StartTime.resolveString(item)
		ev.EndTime = m.EndTime.resolveString(item)
	}
	if s := m.DateRange.resolveString(item); s != "" {
		if first, _, ok := ParseDateRange(s, clk); ok {
			ev.Date = first
		}
	}

	return ev
}

// MarshalJSON omits rules that aren't set. config.RecordAttempt rewrites a
// source file through config.Source after every fetch; without this, every
// unused rule would show up as `"date": {}` etc. in the hand-written file.
func (m Rules) MarshalJSON() ([]byte, error) { //nolint:gocritic // value receiver so json.Marshal also uses it for non-pointer values
	fr := func(r FieldRule) *FieldRule {
		if r == (FieldRule{}) {
			return nil
		}
		return &r
	}
	br := func(r BoolRule) *BoolRule {
		if r == (BoolRule{}) {
			return nil
		}
		return &r
	}
	var price *PriceRule
	if m.Price != (PriceRule{}) {
		price = &m.Price
	}
	return MarshalNoEscape(struct {
		SourceID             *FieldRule `json:"sourceId,omitempty"`
		Title                *FieldRule `json:"title,omitempty"`
		Description          *FieldRule `json:"description,omitempty"`
		Category             *FieldRule `json:"category,omitempty"`
		Organizer            *FieldRule `json:"organizer,omitempty"`
		URL                  *FieldRule `json:"url,omitempty"`
		Image                *FieldRule `json:"image,omitempty"`
		LocationName         *FieldRule `json:"locationName,omitempty"`
		LocationAddress      *FieldRule `json:"locationAddress,omitempty"`
		LocationLat          *FieldRule `json:"locationLat,omitempty"`
		LocationLng          *FieldRule `json:"locationLng,omitempty"`
		PlaceRef             *FieldRule `json:"placeRef,omitempty"`
		Start                *FieldRule `json:"start,omitempty"`
		End                  *FieldRule `json:"end,omitempty"`
		Date                 *FieldRule `json:"date,omitempty"`
		StartTime            *FieldRule `json:"startTime,omitempty"`
		EndTime              *FieldRule `json:"endTime,omitempty"`
		Duration             *FieldRule `json:"duration,omitempty"`
		DateRange            *FieldRule `json:"dateRange,omitempty"`
		EndDate              *FieldRule `json:"endDate,omitempty"`
		Hours                *FieldRule `json:"hours,omitempty"`
		Price                *PriceRule `json:"price,omitempty"`
		TicketRequired       *BoolRule  `json:"ticketRequired,omitempty"`
		RegistrationRequired *BoolRule  `json:"registrationRequired,omitempty"`
		FamilyFriendly       *BoolRule  `json:"familyFriendly,omitempty"`
		Cancelled            *BoolRule  `json:"cancelled,omitempty"`
		Postponed            *BoolRule  `json:"postponed,omitempty"`
		SoldOut              *BoolRule  `json:"soldOut,omitempty"`
	}{
		fr(m.SourceID), fr(m.Title), fr(m.Description), fr(m.Category), fr(m.Organizer), fr(m.URL), fr(m.Image),
		fr(m.LocationName), fr(m.LocationAddress), fr(m.LocationLat), fr(m.LocationLng), fr(m.PlaceRef), fr(m.Start), fr(m.End),
		fr(m.Date), fr(m.StartTime), fr(m.EndTime), fr(m.Duration), fr(m.DateRange), fr(m.EndDate), fr(m.Hours), price,
		br(m.TicketRequired), br(m.RegistrationRequired), br(m.FamilyFriendly), br(m.Cancelled), br(m.Postponed), br(m.SoldOut),
	})
}

// resolveCoords reads a coordinate pair. Either value missing, not a plain
// decimal number, out of range or both 0 (a placeholder) means no
// coordinates at all - half a pair can't place an event.
func resolveCoords(item interface{}, latRule, lngRule FieldRule) (lat, lng float64, ok bool) {
	latS := strings.TrimSpace(latRule.resolveString(item))
	lngS := strings.TrimSpace(lngRule.resolveString(item))
	// ParseFloat would also read hex floats ("0x1p4"), which no source
	// means as degrees.
	if latS == "" || lngS == "" || strings.ContainsAny(latS+lngS, "xX") {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(latS, 64)
	lng, err2 := strconv.ParseFloat(lngS, 64)
	switch {
	case err1 != nil || err2 != nil:
		return 0, 0, false
	case math.IsNaN(lat) || math.IsNaN(lng) || lat < -90 || lat > 90 || lng < -180 || lng > 180:
		return 0, 0, false
	case lat == 0 && lng == 0:
		return 0, 0, false
	}
	return lat, lng, true
}
