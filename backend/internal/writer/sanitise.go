package writer

import (
	"log/slog"
	"regexp"
	"strings"

	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// validate drops events too broken to show sensibly in the frontend
// (missing title, or a date that isn't a plausible YYYY-MM-DD) instead of
// silently writing them into data/events.json. A single source producing
// garbage for one item (a mapping typo, an unexpected null in a feed, ...)
// shouldn't corrupt the calendar - it should show up as a loud log line and
// otherwise be skipped, the same way a failing source is skipped rather
// than treated as fatal (see internal/app).
func validate(events []model.Event, l *slog.Logger) []model.Event {
	kept := make([]model.Event, 0, len(events))
	dropped := 0
	for _, e := range events {
		if strings.TrimSpace(e.Title) == "" || !looksLikeDate(e.Date) {
			dropped++
			continue
		}
		kept = append(kept, e)
	}
	if dropped > 0 {
		l.Warn("dropping events with missing title or invalid date", slog.Int("count", dropped))
	}
	return kept
}

// sanitise is the last line of defence for everything that ends up in
// data/events.json, whatever produced it (mapped feeds, ical, wcs, inbox
// files, events carried over from an earlier run): control characters are
// removed from the text fields, and a link or image that is not a plain
// http(s) URL (a link may also be a mailto address) is dropped, so the event
// falls back to the instance link like one without a URL. Consumers write
// these values into HTML, JSON-LD and iCalendar files.
func sanitise(events []model.Event, l *slog.Logger) {
	dropped := 0
	countDropped := func(raw, u string) string {
		if u == "" && strings.TrimSpace(raw) != "" {
			dropped++
		}
		return u
	}
	for i := range events {
		e := &events[i]
		e.ID = textclean.SingleLine(e.ID)
		e.Title = textclean.SingleLine(e.Title)
		e.Description = textclean.MultiLine(e.Description)
		e.Category = textclean.SingleLine(e.Category)
		for j := range e.Categories {
			e.Categories[j] = textclean.SingleLine(e.Categories[j])
		}
		e.StartTime = textclean.SingleLine(e.StartTime)
		e.EndTime = textclean.SingleLine(e.EndTime)
		e.Location.Name = textclean.SingleLine(e.Location.Name)
		e.Location.Address = textclean.SingleLine(e.Location.Address)
		e.Organizer = textclean.SingleLine(e.Organizer)
		e.Place = textclean.SingleLine(e.Place)
		e.URL = countDropped(e.URL, textclean.SafeLinkOrMailto(e.URL))
		e.Image = countDropped(e.Image, textclean.SafeURL(e.Image))
		e.Language = validLanguage(e.Language)
		e.DescriptionLanguage = validLanguage(e.DescriptionLanguage)
		for lang, t := range e.Translations {
			e.Translations[lang] = model.Translation{
				Title:       textclean.SingleLine(t.Title),
				Description: textclean.MultiLine(t.Description),
				URL:         countDropped(t.URL, textclean.SafeLinkOrMailto(t.URL)),
			}
		}
	}
	if dropped > 0 {
		l.Warn("dropping event links or images that are not plain http(s) URLs", slog.Int("count", dropped))
	}
}

// validLanguage is tag, or "" if it is not a language tag.
func validLanguage(tag string) string {
	tag, _ = langtag.Parse(tag)
	return tag
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func looksLikeDate(s string) bool {
	return dateRe.MatchString(s)
}
