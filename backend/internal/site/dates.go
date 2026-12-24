package site

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/model"
)

var (
	weekdaysDE = []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}
	monthsDE   = []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
)

// priceTextDE is the German price line of the static pages, like priceText
// in web/js/lib/format.js: "kostenlos", "12 €", "VVK 11,34 € · AK 15 €", or ""
// when the price is unknown.
func priceTextDE(p model.Price) string {
	euro := func(v float64) string {
		s := strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1)
		return strings.TrimSuffix(s, ",00") + " €"
	}
	switch {
	case p.Free:
		return "kostenlos"
	case p.Labelled():
		var parts []string
		if p.Advance != nil {
			parts = append(parts, "VVK "+euro(*p.Advance))
		}
		if p.Door != nil {
			parts = append(parts, "AK "+euro(*p.Door))
		}
		return strings.Join(parts, " · ")
	case p.Amount != nil:
		return euro(*p.Amount)
	}
	return ""
}

// shortDateDE: "Sa 21.11."
func shortDateDE(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%s %d.%d.", weekdaysDE[t.Weekday()][:2], t.Day(), int(t.Month()))
}

func longDateDE(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%s, %d. %s %d", weekdaysDE[t.Weekday()], t.Day(), monthsDE[t.Month()-1], t.Year())
}

// isoDateTime renders date + clock as ISO 8601 with the instance's UTC
// offset in loc ("2026-11-21T19:00:00+01:00"), or the bare date without a
// time.
func isoDateTime(date, clock string, loc *time.Location) string {
	if clock == "" {
		return date
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, loc)
	if err != nil {
		return date
	}
	return t.Format(time.RFC3339)
}
