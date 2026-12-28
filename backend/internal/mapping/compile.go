package mapping

import (
	"fmt"
	"regexp"
)

// Compile compiles every regular expression of the mapping once, so that
// BuildEvent does not compile per item. It returns an error naming the rule
// and the compile error for the first invalid expression. Call it on the
// mapping a source uses before the first BuildEvent; rules whose regex is
// not compiled ignore it.
func (m *Rules) Compile() error {
	fields := []struct {
		name string
		rule *FieldRule
	}{
		{"sourceId", &m.SourceID}, {"title", &m.Title}, {"description", &m.Description},
		{"category", &m.Category}, {"organizer", &m.Organizer}, {"url", &m.URL},
		{"image", &m.Image}, {"locationName", &m.LocationName},
		{"locationAddress", &m.LocationAddress}, {"locationLat", &m.LocationLat},
		{"locationLng", &m.LocationLng}, {"placeRef", &m.PlaceRef},
		{"start", &m.Start}, {"end", &m.End}, {"date", &m.Date},
		{"startTime", &m.StartTime}, {"endTime", &m.EndTime}, {"duration", &m.Duration},
		{"dateRange", &m.DateRange}, {"endDate", &m.EndDate}, {"hours", &m.Hours},
	}
	for _, f := range fields {
		re, err := compileRule(f.name, "regex", f.rule.Regex)
		if err != nil {
			return err
		}
		f.rule.re = re
	}
	return m.Price.compile()
}

func (r *PriceRule) compile() (err error) {
	if r.amountRe, err = compileRule("price", "amountRegex", r.AmountRegex); err != nil {
		return err
	}
	if r.advanceRe, err = compileRule("price", "advanceRegex", r.AdvanceRegex); err != nil {
		return err
	}
	r.doorRe, err = compileRule("price", "doorRegex", r.DoorRegex)
	return err
}

// compileRule compiles expr, or returns nil for an empty one.
func compileRule(rule, key, expr string) (*regexp.Regexp, error) {
	if expr == "" {
		return nil, nil
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("mapping %s: %s: %w", rule, key, err)
	}
	return re, nil
}
