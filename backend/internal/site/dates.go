package site

import (
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/model"
)

// priceText is the price line of the static pages, like priceText
// in web/js/lib/format.js: "free", "€12", "Advance €11.34 · Door €15", or ""
// when the price is unknown.
func priceText(p model.Price, texts *i18n.Catalogue) string {
	euro := func(v float64) string {
		s := strings.TrimSuffix(strconv.FormatFloat(v, 'f', 2, 64), ".00")
		s = strings.Replace(s, ".", texts.T("backend.number.decimal"), 1)
		return texts.T("backend.price.euro", "amount", s)
	}
	switch {
	case p.Free:
		return texts.T("backend.price.free")
	case p.Labelled():
		var parts []string
		if p.Advance != nil {
			parts = append(parts, texts.T("price.advance", "price", euro(*p.Advance)))
		}
		if p.Door != nil {
			parts = append(parts, texts.T("price.door", "price", euro(*p.Door)))
		}
		return strings.Join(parts, " · ")
	case p.Amount != nil:
		return euro(*p.Amount)
	}
	return ""
}

// dateText formats the day date (YYYY-MM-DD) with format; anything else stays
// as it is.
func dateText(date string, format func(time.Time) string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return format(t)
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
