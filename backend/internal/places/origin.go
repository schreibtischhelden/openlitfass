package places

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// Origin says where one detail of a place comes from, e.g. its opening
// hours from OpenStreetMap, so visitors can judge and check it.
type Origin struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	// Checked is the day (YYYY-MM-DD) the detail was last compared with
	// the source.
	Checked string `json:"checked,omitempty"`
	// Unconfirmed marks a detail that no second source or visit backs up.
	Unconfirmed bool `json:"unconfirmed,omitempty"`
}

// OriginOf returns the source of the detail key, or nil (also for the
// templates, where a nil pointer is false).
func (p Place) OriginOf(key string) *Origin {
	o, ok := p.Origin[key]
	if !ok {
		return nil
	}
	return &o
}

// CheckedDE returns Checked as a German date ("22.11.2026") for the
// static place pages, or "" without one.
func (o Origin) CheckedDE() string {
	d, err := time.Parse("2006-01-02", o.Checked)
	if err != nil {
		return ""
	}
	return d.Format("02.01.2006")
}

// maxOriginName caps the length of Origin.Name in characters.
const maxOriginName = 100

// originFields maps the keys allowed in Place.Origin to the value they
// describe; a source for an empty field is an error.
var originFields = map[string]func(Place) string{
	"address":      func(p Place) string { return p.Address },
	"hours":        func(p Place) string { return p.Hours },
	"openingHours": func(p Place) string { return p.OpeningHours },
	"season":       func(p Place) string { return p.Season },
	"description":  func(p Place) string { return p.Description },
	"url":          func(p Place) string { return p.URL },
}

// checkOrigin validates p.Origin; the error names the field key. A
// "checked" date may lie at most one day after today of clk.
func checkOrigin(p Place, clk model.Clock) error {
	keys := make([]string, 0, len(p.Origin))
	for k := range p.Origin {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		o := p.Origin[k]
		value, ok := originFields[k]
		switch {
		case !ok:
			return fmt.Errorf("origin %q: not a place detail that can have a source (address, description, hours, openingHours, season, url)", k)
		case strings.TrimSpace(value(p)) == "":
			return fmt.Errorf("origin %q: the place has no %s", k, k)
		case strings.TrimSpace(o.Name) == "":
			return fmt.Errorf("origin %q: name is missing", k)
		case utf8.RuneCountInString(o.Name) > maxOriginName:
			return fmt.Errorf("origin %q: name is longer than %d characters", k, maxOriginName)
		case o.URL != "" && textclean.SafeURL(o.URL, false) == "":
			return fmt.Errorf("origin %q: url %q must be an absolute http or https URL", k, o.URL)
		}
		if o.Checked != "" {
			d, err := time.ParseInLocation("2006-01-02", o.Checked, clk.Loc)
			if err != nil {
				return fmt.Errorf("origin %q: checked %q must be a date YYYY-MM-DD", k, o.Checked)
			}
			// One day of slack: a build just after midnight, or on a
			// runner in another zone, must not fail on today's date.
			today := clk.LocalNow()
			limit := time.Date(today.Year(), today.Month(), today.Day()+1, 0, 0, 0, 0, clk.Loc)
			if d.After(limit) {
				return fmt.Errorf("origin %q: checked %q is in the future", k, o.Checked)
			}
		}
	}
	return nil
}
