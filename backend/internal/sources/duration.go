package sources

import (
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// The forms of a duration: "108", "108 min", "1:48" and "PT1H48M".
var (
	durationMinutes = regexp.MustCompile(`^(?i)(\d{1,4})\s*(?:m|min|min\.|mins|minutes?|minuten?)?$`)
	durationClock   = regexp.MustCompile(`^(\d{1,2}):([0-5]\d)$`)
	durationISO     = regexp.MustCompile(`^(?i)PT(?:(\d{1,2})H)?(?:(\d{1,4})M)?(?:\d{1,6}S)?$`)
)

// parseRunningTime reads a duration in minutes; false for anything else, and
// for none or more than a day.
func parseRunningTime(text string) (int, bool) {
	text = strings.TrimSpace(text)
	minutes := 0
	number := func(s string) int {
		n, _ := strconv.Atoi(s) // digits only, "" is 0
		return n
	}
	if m := durationMinutes.FindStringSubmatch(text); m != nil {
		minutes = number(m[1])
	} else if m := durationClock.FindStringSubmatch(text); m != nil {
		minutes = number(m[1])*60 + number(m[2])
	} else if m := durationISO.FindStringSubmatch(text); m != nil {
		minutes = number(m[1])*60 + number(m[2])
	}
	return minutes, minutes > 0 && minutes <= model.MaxDuration
}

// readDurations turns the durations the mapping found into minutes. One that
// cannot be read is left out, with one warning for the source. extra is the
// source's "durationExtra", added to each; nil is none.
func readDurations(events []model.Event, source string, extra *int, l *slog.Logger) {
	added := 0
	if extra != nil {
		added = max(0, min(*extra, model.MaxDurationExtra))
	}
	unreadable, example := 0, ""
	for i := range events {
		text := strings.TrimSpace(events[i].DurationText)
		if text == "" {
			continue
		}
		if minutes, ok := parseRunningTime(text); ok {
			events[i].AssumedDuration = minutes + added
			continue
		}
		unreadable++
		example = text
	}
	if unreadable > 0 {
		logging.OrDiscard(l).Warn("duration cannot be read, ignored", slog.String("source", source), slog.Int("events", unreadable), logging.Text("example", example))
	}
}
