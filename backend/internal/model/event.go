// Package model defines the normalized event schema shared by every source
// and written out as JSON for the frontend to consume.
//
// The shape of Event is dictated by the front end (web/js/ reads
// ev.title, ev.description, ev.category, ev.date, ev.startTime, ev.endTime,
// ev.location.name, ev.price.free/.amount) — keep them in sync if either
// side changes.
package model

import (
	"cmp"
	"time"
)

// DefaultTimezone is used when an instance doesn't set "timezone" in its
// instance.json.
const DefaultTimezone = "Europe/Berlin"

// Location describes where an event takes place.
type Location struct {
	Name    string   `json:"name"`
	Address string   `json:"address,omitempty"`
	Lat     *float64 `json:"lat,omitempty"`
	Lng     *float64 `json:"lng,omitempty"`
}

// Price describes ticket cost in euros. An event has one of:
//   - nothing (Free false, every amount nil): the price is unknown;
//   - Free: known to be free, every amount nil;
//   - Amount: one price whose kind the source doesn't say ("Preis");
//   - Advance and/or Door: the advance-sale (Vorverkauf) and box-office
//     (Abendkasse) price.
//
// Amount and Advance/Door don't mix: labelled prices win (see Normalize and
// mapping.PriceRule). Amount marshals to JSON null when unset, as it always
// has; Advance and Door are left out.
type Price struct {
	Free    bool     `json:"free"`
	Amount  *float64 `json:"amount"`
	Advance *float64 `json:"advance,omitempty"`
	Door    *float64 `json:"door,omitempty"`
}

// Labelled reports whether the advance or the door price is set.
func (p Price) Labelled() bool { return p.Advance != nil || p.Door != nil }

// Known reports whether anything is known about the price.
func (p Price) Known() bool { return p.Free || p.Amount != nil || p.Labelled() }

// Normalize applies the price rules to a price that didn't come through a
// mapping (an inbox file, another instance's events.json): free clears the
// amounts, labelled prices win over Amount, a labelled price of 0 or less
// next to a positive one means "not given" (buehne.example shows
// "Abendkasse 0.00 €" next to the advance price), and labelled prices that
// are all 0 mean free.
func (p Price) Normalize() Price {
	if p.Free {
		return Price{Free: true}
	}
	if !p.Labelled() {
		return p
	}
	p.Amount = nil
	positive := func(v *float64) bool { return v != nil && *v > 0 }
	if positive(p.Advance) || positive(p.Door) {
		if !positive(p.Advance) {
			p.Advance = nil
		}
		if !positive(p.Door) {
			p.Door = nil
		}
		return p
	}
	if (p.Advance != nil && *p.Advance == 0) || (p.Door != nil && *p.Door == 0) {
		return Price{Free: true}
	}
	return Price{}
}

// SourceRef identifies which fetcher produced an event and the event's id
// within that source. Not part of the public JSON — used internally to
// derive a stable Event.ID and to dedupe across runs.
type SourceRef struct {
	Name     string
	SourceID string
}

// Translation holds the texts of an event in a further language. An empty
// field has none: the text of the event stands for it.
type Translation struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// URL is the page of the event in that language, if it is another one.
	URL string `json:"url,omitempty"`
}

// Event is the normalized, frontend-ready representation of a single
// event.
type Event struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Category is the event's main category: icon, filter menu and card
	// label. It is the first entry of the source's categories that the
	// source's categoryMap knows, otherwise the first one.
	Category string `json:"category"`
	// Categories lists every category the source gave (split by the
	// source's categorySeparator), narrowed by categoryFilter.include/
	// exclude and mapped via categoryMap. Order as in the source, no
	// duplicates. Can be empty; such events are kept unless
	// categoryFilter.deny contains "".
	Categories []string `json:"categories,omitempty"`
	Date       string   `json:"date"`      // YYYY-MM-DD, instance-local (Clock.Loc)
	StartTime  string   `json:"startTime"` // HH:MM, instance-local (Clock.Loc)
	EndTime    string   `json:"endTime"`   // HH:MM, instance-local (Clock.Loc)
	// AssumedDuration is how long an event without an end is taken to last,
	// in minutes (see AssumeDuration). The front end uses it to tell whether
	// the event runs or has ended; it is never shown as an end time.
	AssumedDuration int `json:"assumedDuration,omitempty"`
	// ShowEstimatedEnd has the site show the start plus AssumedDuration as the
	// end ("showEstimatedEnd" of the source or instance), see ShownEnd.
	ShowEstimatedEnd bool `json:"showEstimatedEnd,omitempty"`
	// DurationText is the duration as the source's mapping found it.
	DurationText string   `json:"-"`
	Location     Location `json:"location"`
	Price        Price    `json:"price"`
	Organizer    string   `json:"organizer,omitempty"`
	URL          string   `json:"url,omitempty"`
	// Image is the absolute https URL of the event's image at the source.
	// openLitfass never copies or serves it: link previews (og:image) and
	// the front end reference it directly, the front end only as far as the
	// visitor's "images" setting allows. Kept only for sources with
	// "images": true (see config.Source.Images).
	Image string `json:"image,omitempty"`
	// SourceName is the public copy of Source.Name (set by writer.WriteWith),
	// so the frontend can look up the source's label in data/sources.json.
	// "inbox" for hand-authored events.
	SourceName string `json:"source,omitempty"`
	// Sources lists every source that reported this event (winner first)
	// when the same event came from several sources and was merged (see
	// merge.AcrossSources); a single entry otherwise.
	Sources []string `json:"sources,omitempty"`
	// Aliases are further ids that lead to this event: the ids events had
	// on their own before the fuzzy merge (instance.json "fuzzyMerge",
	// see merge.Fuzzy) joined them with this one. The frontend opens
	// this event for them and moves saved stars over; build-site writes a
	// forwarding page for each, so earlier links keep working. Ids of the
	// previous run stay (merge.KeepPreviousIDs), also when another source
	// wins the merge.
	Aliases []string `json:"aliases,omitempty"`

	// Cross-cutting attributes, not categories: an event can be all, some or
	// none of these regardless of its Category. Deliberately real bool
	// fields (not pointers, no omitempty) so the frontend's attribute
	// filter row (ATTRIBUTES in web/js/lib/filter.js: Kostenlos/Ticketpflichtig/
	// Anmeldung erforderlich/Familie & Kinder) always sees an explicit
	// true/false rather than an absent field defaulting ambiguously.
	//
	// TicketRequired and RegistrationRequired existed in the frontend and
	// in data/events.json's demo data from the start, but had no backing
	// field here - a real fetch run would have silently omitted them.
	// FamilyFriendly is new: it replaces "Familie & Kinder" as a category
	// value (see internal/categories and https://docs.openlitfass.org/?page=categories)
	// now that categories are audience-neutral
	// topic areas.
	TicketRequired       bool `json:"ticketRequired"`
	RegistrationRequired bool `json:"registrationRequired"`
	FamilyFriendly       bool `json:"familyFriendly"`

	// Cancelled marks an event the source reports as called off. Such
	// events are kept (and shown as "abgesagt" in the frontend) instead of
	// silently disappearing, so people who planned to go find out. Set by
	// the source (ical STATUS:CANCELLED, wcs hidden occurrences, a mapping
	// rule, the inbox) or by the title heuristic in withCommonFilters
	// ("Abgesagt: …").
	Cancelled bool `json:"cancelled"`
	// Postponed refines Cancelled: the source reports the event as moved
	// to a date that is not this one ("verschoben"). A postponed event is
	// always also Cancelled (sources.withCommonFilters makes sure), so
	// filters, iCal (STATUS:CANCELLED) and consumers that only know
	// "cancelled" keep treating the slot as not taking place; the front
	// end says "verschoben" instead of "abgesagt", JSON-LD uses
	// EventPostponed. The new date, if known, is usually a separate event.
	Postponed bool `json:"postponed,omitempty"`
	// SoldOut marks an event the source reports as sold out. It stays
	// listed (shown as "ausverkauft"); JSON-LD sets offers.availability
	// to SoldOut. Set by a mapping rule or the inbox, never from the title.
	SoldOut bool `json:"soldOut,omitempty"`

	// Place refers to the place the event belongs to: a place id or one of
	// a place's refs in <instance>/places.json (e.g. "vow:5809"). Set by the
	// source ("place" in the source file or the inbox file, "placeRef" in
	// the mapping); empty means "find the place by its match terms".
	Place string `json:"place,omitempty"`
	// PlaceID is the id of the place the event belongs to, resolved by
	// build-site from Place or the match terms (places.File.Assign). Empty
	// in data/events.json written by fetch; the front end reads it from the
	// built site.
	PlaceID string `json:"placeId,omitempty"`

	// Imported marks an event taken over from another openLitfass instance
	// ("type": "openlitfass") that no source of this instance reports
	// itself. Such events are not passed on to further instances (see the
	// openlitfass source in package sources), so an event travels at most
	// one hop.
	Imported bool `json:"imported,omitempty"`

	// Language is the language of the texts, a tag such as "en". Within a
	// fetch run every event has one; events.json leaves it out where it is
	// that of the content of the instance (instance.json "contentLanguage").
	Language string `json:"language,omitempty"`
	// DescriptionLanguage is the language of the description if it came from
	// a source in another language than the rest (merge.AcrossSources).
	DescriptionLanguage string `json:"descriptionLanguage,omitempty"`

	// Translations are the texts in further languages, by language. Not part
	// of events.json, or every visitor would load all languages: they are in
	// data/translations.<language>.json (writer.WriteTranslations).
	Translations map[string]Translation `json:"-"`

	Source   SourceRef `json:"-"`
	LastSeen time.Time `json:"-"`
}

// LanguageOfDescription is the language of the description.
func (e *Event) LanguageOfDescription() string {
	return cmp.Or(e.DescriptionLanguage, e.Language)
}
