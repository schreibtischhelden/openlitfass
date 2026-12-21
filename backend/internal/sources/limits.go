package sources

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// The response limit (httpfetch.ReadBody) bounds what is read from a source, not what
// it turns into: a few hundred kilobytes can describe hundreds of thousands
// of items, or one field of many megabytes that every visitor then
// downloads. The limits below bound what one source contributes to a run.
// No honest source reaches them.
//
// Over a limit a source either fails (its previous events are kept, like
// after any error) or is cut, never more: the run and the other sources go
// on.
//
//   - Structure of one response (fail): maxJSONElements, maxXMLTags,
//     maxHTMLTags, maxICalLines. Checked on the raw bytes, before a parser
//     allocates a node per element.
//   - Items of one run (fail): rawItemLimit, ten times the event limit.
//     Counted while mapping, before the common filters, so that items which
//     are dropped later (past, outside daysAhead, no title) are bounded too.
//   - Events of one run (cut): MaxEventsPerSource, after the common filters;
//     the events with the earliest dates are kept.
//   - Field lengths (cut): the max*Runes constants; an over-long link or
//     image is dropped.

// DefaultMaxEventsPerSource is the number of events one source may
// contribute to a run unless the instance sets another one
// (instance.json maxEventsPerSource, OL_MAX_EVENTS_PER_SOURCE).
const DefaultMaxEventsPerSource = 5000

// rawItemFactor: a source may deliver this many times the event limit as
// items (mapped, before the common filters) in one run.
const rawItemFactor = 10

const (
	maxJSONElements = 1_000_000
	maxXMLTags      = 1_000_000
	maxHTMLTags     = 250_000
	maxICalLines    = 500_000
)

// Field lengths in characters. Descriptions have
// textclean.MaxDescriptionRunes.
const (
	maxTitleRunes    = 300
	maxNameRunes     = 200 // location name, organiser, place reference
	maxAddressRunes  = 300
	maxCategoryRunes = 100
	maxClockBytes    = 16 // startTime, endTime ("HH:MM")
	maxURLBytes      = 2048
	// maxCategoriesPerEvent caps Event.Categories.
	maxCategoriesPerEvent = 20
)

var maxEventsPerSource atomic.Int64

// SetMaxEventsPerSource sets the number of events one source may contribute
// to a run; values below 1 select DefaultMaxEventsPerSource.
func SetMaxEventsPerSource(n int) {
	if n < 1 {
		n = DefaultMaxEventsPerSource
	}
	maxEventsPerSource.Store(int64(n))
}

// MaxEventsPerSource is the limit set by SetMaxEventsPerSource.
func MaxEventsPerSource() int {
	if n := maxEventsPerSource.Load(); n > 0 {
		return int(n)
	}
	return DefaultMaxEventsPerSource
}

// rawItemLimit is the number of items one source may map in one run.
func rawItemLimit() int { return MaxEventsPerSource() * rawItemFactor }

// checkItemCount fails a source that delivers more than rawItemLimit
// items. Call it with the number of items before allocating events for
// them.
func checkItemCount(n int) error {
	if limit := rawItemLimit(); n > limit {
		return fmt.Errorf("more than %d items in one run (%d times the limit of %d events per source)", limit, rawItemFactor, MaxEventsPerSource())
	}
	return nil
}

// checkJSONSize fails for a document with more than maxJSONElements values.
// It counts the opening brackets and commas outside strings, which is the
// number of values give or take the first element of each container.
func checkJSONSize(data []byte) error {
	n := 0
	inString := false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			switch c {
			case '\\':
				i++
			case '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[', ',':
			n++
			if n > maxJSONElements {
				return fmt.Errorf("response holds more than %d JSON values", maxJSONElements)
			}
		}
	}
	return nil
}

// checkMarkupSize fails for an XML or HTML document with more than limit
// tags.
func checkMarkupSize(data []byte, limit int) error {
	if bytes.Count(data, []byte{'<'}) > limit {
		return fmt.Errorf("response holds more than %d tags", limit)
	}
	return nil
}

// checkICalSize fails for a calendar with more than maxICalLines lines.
func checkICalSize(body string) error {
	lines := strings.Count(body, "\n")
	if lines == 0 {
		lines = strings.Count(body, "\r")
	}
	if lines > maxICalLines {
		return fmt.Errorf("calendar holds more than %d lines", maxICalLines)
	}
	return nil
}

// withLimits wraps a source of a publisher (not the inbox, which the
// instance's own editors write): after the common filters it drops items
// that cannot be shown, cuts over-long fields and keeps at most
// MaxEventsPerSource events.
func withLimits(inner Source) Source {
	return &limitingSource{inner: inner}
}

type limitingSource struct {
	inner Source
}

func (l *limitingSource) Name() string { return l.inner.Name() }

func (l *limitingSource) Fetch(ctx context.Context) ([]model.Event, error) {
	events, err := l.inner.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return applyLimits(l.inner.Name(), events, MaxEventsPerSource()), nil
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// applyLimits drops events without a title or a valid date (writer.Write
// would drop them at the end of the run; until then they would take up
// memory), cuts the text fields and keeps at most limit events: the ones
// with the earliest dates, in their original order.
func applyLimits(source string, events []model.Event, limit int) []model.Event {
	kept := events[:0]
	unusable, cut := 0, 0
	for i := range events {
		e := events[i]
		if strings.TrimSpace(e.Title) == "" || !dateRe.MatchString(e.Date) {
			unusable++
			continue
		}
		if limitFields(&e) {
			cut++
		}
		kept = append(kept, e)
	}
	clear(events[len(kept):]) // let go of the dropped events' strings
	if unusable > 0 {
		log.Printf("source %q: dropping %d item(s) with missing title or invalid date", source, unusable)
	}
	if cut > 0 {
		log.Printf("source %q: %d event(s) had over-long fields, cut", source, cut)
	}
	if len(kept) <= limit {
		return kept
	}

	log.Printf("source %q: %d events, keeping the %d with the earliest dates (maxEventsPerSource)", source, len(kept), limit)
	dates := make([]string, len(kept))
	for i := range kept {
		dates[i] = kept[i].Date
	}
	sort.Strings(dates)
	last := dates[limit-1] // events on this day are kept while there is room
	room := limit - sort.SearchStrings(dates, last)
	out := kept[:0]
	for i := range kept {
		switch d := kept[i].Date; {
		case d < last:
			out = append(out, kept[i])
		case d == last && room > 0:
			room--
			out = append(out, kept[i])
		}
	}
	clear(kept[len(out):])
	return out
}

// limitFields cuts the text fields of e to their maximum lengths and
// reports whether it changed anything.
func limitFields(e *model.Event) bool {
	changed := false
	text := func(s *string, limit int) {
		// Every rune takes at least one byte: no need to count short strings.
		if len(*s) <= limit || utf8.RuneCountInString(*s) <= limit {
			return
		}
		*s = textclean.Truncate(*s, limit)
		changed = true
	}
	drop := func(s *string, limit int) {
		if len(*s) > limit {
			*s = ""
			changed = true
		}
	}
	text(&e.Title, maxTitleRunes)
	// CleanMultiline cuts at MaxDescriptionRunes and appends " …".
	text(&e.Description, textclean.MaxDescriptionRunes+2)
	text(&e.Category, maxCategoryRunes)
	if len(e.Categories) > maxCategoriesPerEvent {
		e.Categories = e.Categories[:maxCategoriesPerEvent]
		changed = true
	}
	for i := range e.Categories {
		text(&e.Categories[i], maxCategoryRunes)
	}
	text(&e.Location.Name, maxNameRunes)
	text(&e.Location.Address, maxAddressRunes)
	text(&e.Organizer, maxNameRunes)
	text(&e.Place, maxNameRunes)
	drop(&e.StartTime, maxClockBytes)
	drop(&e.EndTime, maxClockBytes)
	drop(&e.URL, maxURLBytes)
	drop(&e.Image, maxURLBytes)
	return changed
}
