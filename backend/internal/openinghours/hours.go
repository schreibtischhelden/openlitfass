// Package openinghours parses a subset of the OpenStreetMap opening_hours
// syntax (Parse) and turns the rules into a table for the place pages
// (View) and into schema.org openingHours values (Schema).
package openinghours

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Opening hours: a place's "hours" use a subset of the OpenStreetMap
// opening_hours syntax (https://wiki.openstreetmap.org/wiki/Key:opening_hours),
// for example
//
//	Apr-Sep Mo-Fr 09:00-17:30; Oct-Mar Mo-Fr 09:00-16:30; Sa,Su,PH 09:00-16:00; Dec 24-26 off
//
// Rules are separated by ";"; a later rule replaces earlier ones on the days
// it applies to. A rule that follows a time span after "," ("Mo-Fr
// 10:00-18:00, Sa 10:00-14:00") adds to the earlier ones instead. A rule is
//
//	[year] [dates] [weekdays] [times] [modifier] [comment]
//
//	year      2026 (only with dates; the dates of that year)
//	dates     Jan | Apr-Sep | Oct-Mar | Dec 24 | Dec 24-26 | Dec 24-Jan 02 | Apr 15-Sep 30, comma-separated
//	weekdays  Mo Tu We Th Fr Sa Su and ranges (Mo-Fr, Fr-Mo), PH for public holidays, comma-separated
//	times     09:00-18:00, comma-separated; an end before the start runs past midnight; or 24/7
//	modifier  open | off | closed | unknown
//	comment   "nach Vereinbarung"
//
// Not supported (Parse reports them): school holidays (SH), sunrise and
// sunset, week numbers, the n-th weekday of a month (Su[1]), open ends (+),
// fallback rules (||), easter and year ranges.
//
// The frontend gets the parsed rules (places.Place.HoursRules) and does not parse
// the syntax itself: it only evaluates them for "open now".

// MaxLength caps the hours text of one place.
const MaxLength = 2000

// Rule is one parsed rule.
type Rule struct {
	// Dates limit the rule to these date ranges; empty = all year.
	Dates []DateRange `json:"dates,omitempty"`
	// Days are the weekdays the rule applies to, 0 = Monday … 6 = Sunday.
	// Empty and PH false = every day.
	Days []int `json:"days,omitempty"`
	// PH: the rule applies on public holidays (File.HolidayDates).
	PH bool `json:"ph,omitempty"`
	// Times are the opening spans in minutes after midnight; End may exceed
	// 1440 when a span runs past midnight. Empty and neither Off nor
	// Unknown = open all day.
	Times []Span `json:"times,omitempty"`
	// Off: closed on these days.
	Off bool `json:"off,omitempty"`
	// Unknown: the hours on these days are not known (see Comment).
	Unknown bool `json:"unknown,omitempty"`
	// Additional rules add their times instead of replacing earlier rules.
	Additional bool   `json:"additional,omitempty"`
	Comment    string `json:"comment,omitempty"`

	text string // the rule as written, for JSON-LD
}

// DateRange is a yearly range of days as month*100+day, From > To wraps
// around the new year. With Year it applies only to the range starting in
// that year.
type DateRange struct {
	Year int `json:"year,omitempty"`
	From int `json:"from"`
	To   int `json:"to"`
}

// Span is an opening span in minutes after midnight.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

var monthNames = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}

var dayNames = map[string]int{"mo": 0, "tu": 1, "we": 2, "th": 3, "fr": 4, "sa": 5, "su": 6}

var monthDays = [13]int{0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

// unsupported names a few OSM features with a clearer message than
// "unexpected".
var unsupported = map[string]string{
	"sh":      "school holidays (SH) are not supported",
	"sunrise": "sunrise and sunset are not supported",
	"sunset":  "sunrise and sunset are not supported",
	"dawn":    "dawn and dusk are not supported",
	"dusk":    "dawn and dusk are not supported",
	"week":    "week numbers are not supported",
	"easter":  "easter is not supported",
}

type tokKind int

const (
	tWord tokKind = iota
	tNum
	tTime
	tDash
	tComma
	tComment
	t247
	tOther
)

type token struct {
	kind tokKind
	text string
	n    int // tNum: value; tTime: minutes
}

//nolint:funlen,gocognit,revive // existing code over the size and complexity limits, reduced on its next change (#238)
func tokenize(s string) ([]token, error) {
	var out []token
	r := []rune(s)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '"':
			j := i + 1
			for j < len(r) && r[j] != '"' {
				j++
			}
			if j == len(r) {
				return nil, errors.New("comment without closing quote")
			}
			out = append(out, token{kind: tComment, text: string(r[i+1 : j])})
			i = j + 1
		case c == '-' || c == '–' || c == '—':
			out = append(out, token{kind: tDash, text: "-"})
			i++
		case c == ',':
			out = append(out, token{kind: tComma, text: ","})
			i++
		case unicode.IsLetter(c):
			j := i
			for j < len(r) && unicode.IsLetter(r[j]) {
				j++
			}
			out = append(out, token{kind: tWord, text: string(r[i:j])})
			i = j
		case c >= '0' && c <= '9':
			j := i
			for j < len(r) && r[j] >= '0' && r[j] <= '9' {
				j++
			}
			num := string(r[i:j])
			if num == "24" && j+1 < len(r) && r[j] == '/' && r[j+1] == '7' {
				out = append(out, token{kind: t247, text: "24/7"})
				i = j + 2
				continue
			}
			if j < len(r) && r[j] == ':' {
				k := j + 1
				for k < len(r) && r[k] >= '0' && r[k] <= '9' {
					k++
				}
				h, _ := strconv.Atoi(num)
				m, _ := strconv.Atoi(string(r[j+1 : k]))
				if len(num) > 2 || k-j-1 != 2 || h > 24 || m > 59 || (h == 24 && m != 0) {
					return nil, fmt.Errorf("invalid time %q", string(r[i:k]))
				}
				out = append(out, token{kind: tTime, text: string(r[i:k]), n: h*60 + m})
				i = k
				continue
			}
			if len(num) > 4 {
				return nil, fmt.Errorf("invalid number %q", num)
			}
			n, _ := strconv.Atoi(num)
			out = append(out, token{kind: tNum, text: num, n: n})
			i = j
		default:
			out = append(out, token{kind: tOther, text: string(c)})
			i++
		}
	}
	return out, nil
}

// splitRules splits s at ";" outside comments.
func splitRules(s string) []string {
	var out []string
	quoted, start := false, 0
	for i, c := range s {
		switch {
		case c == '"':
			quoted = !quoted
		case c == ';' && !quoted:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// Parse parses an opening_hours text (see the package comment above).
func Parse(s string) ([]Rule, error) {
	if len(s) > MaxLength {
		return nil, fmt.Errorf("longer than %d characters", MaxLength)
	}
	if strings.Contains(s, "||") {
		return nil, errors.New("fallback rules (||) are not supported")
	}
	var rules []Rule
	for _, part := range splitRules(s) {
		if strings.TrimSpace(part) == "" {
			continue
		}
		toks, err := tokenize(part)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", strings.TrimSpace(part), err)
		}
		p := &ruleParser{toks: toks}
		got, err := p.rules()
		if err != nil {
			return nil, fmt.Errorf("%q: %w", strings.TrimSpace(part), err)
		}
		for i := range got {
			if i == 0 {
				got[i].text = strings.TrimSpace(part)
			}
		}
		rules = append(rules, got...)
	}
	if len(rules) == 0 {
		return nil, errors.New("no rules")
	}
	return rules, nil
}

type ruleParser struct {
	toks []token
	pos  int
}

func (p *ruleParser) peek() *token {
	if p.pos < len(p.toks) {
		return &p.toks[p.pos]
	}
	return nil
}

func (p *ruleParser) next() *token {
	t := p.peek()
	if t != nil {
		p.pos++
	}
	return t
}

func (p *ruleParser) isWord(names map[string]int) bool {
	t := p.peek()
	if t == nil || t.kind != tWord {
		return false
	}
	_, ok := names[strings.ToLower(t.text)]
	return ok
}

func (p *ruleParser) isPH() bool {
	t := p.peek()
	return t != nil && t.kind == tWord && strings.EqualFold(t.text, "PH")
}

// rules parses one ";"-separated part: a rule and any additional rules
// that follow it after ",".
func (p *ruleParser) rules() ([]Rule, error) {
	var out []Rule
	additional := false
	for {
		r, more, err := p.rule()
		if err != nil {
			return nil, err
		}
		r.Additional = additional
		out = append(out, r)
		if !more {
			return out, nil
		}
		additional = true
	}
}

// rule parses one rule; more reports a "," that starts an additional rule.
//
//nolint:funlen,gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func (p *ruleParser) rule() (r Rule, more bool, err error) {
	if t := p.peek(); t != nil && t.kind == tNum && len(t.text) == 4 {
		year := p.next().n
		if !p.isWord(monthNames) {
			return r, false, errors.New("a year must be followed by a month")
		}
		if r.Dates, err = p.dates(year); err != nil {
			return r, false, err
		}
	} else if p.isWord(monthNames) {
		if r.Dates, err = p.dates(0); err != nil {
			return r, false, err
		}
	}
	if p.isWord(dayNames) || p.isPH() {
		if err := p.weekdays(&r); err != nil {
			return r, false, err
		}
	}
	timed := false
	if t := p.peek(); t != nil && t.kind == t247 {
		p.next()
		r.Times = []Span{{0, 1440}}
		timed = true
	} else if t != nil && t.kind == tTime {
		if r.Times, err = p.times(); err != nil {
			return r, false, err
		}
		timed = true
	}
	if t := p.peek(); t != nil && t.kind == tWord {
		switch strings.ToLower(t.text) {
		case "open":
			p.next()
		case "off", "closed":
			p.next()
			r.Off, r.Times = true, nil
		case "unknown":
			p.next()
			r.Unknown, r.Times = true, nil
		}
	}
	if t := p.peek(); t != nil && t.kind == tComment {
		r.Comment = strings.TrimSpace(p.next().text)
		if !timed && !r.Off {
			r.Unknown = true
		}
	}
	t := p.peek()
	if t == nil {
		if len(r.Dates) == 0 && len(r.Days) == 0 && !r.PH && !timed && !r.Off && !r.Unknown && r.Comment == "" {
			return r, false, errors.New("empty rule")
		}
		return r, false, nil
	}
	if t.kind == tComma && (timed || r.Off || r.Unknown) {
		p.next()
		if p.peek() == nil {
			return r, false, errors.New("nothing after \",\"")
		}
		return r, true, nil
	}
	return r, false, p.unexpected(t)
}

func (p *ruleParser) unexpected(t *token) error {
	if what, ok := unsupported[strings.ToLower(t.text)]; ok {
		return errors.New(what)
	}
	switch t.text {
	case "[":
		return errors.New("the n-th weekday of a month (Su[1]) is not supported")
	case "+":
		return errors.New("open ends (+) are not supported")
	}
	return fmt.Errorf("unexpected %q", t.text)
}

func (p *ruleParser) month() int {
	return monthNames[strings.ToLower(p.next().text)]
}

// day reads an optional day of month after a month.
func (p *ruleParser) day(month int) (int, bool, error) {
	t := p.peek()
	if t == nil || t.kind != tNum || len(t.text) > 2 {
		return 0, false, nil
	}
	p.next()
	if t.n < 1 || t.n > monthDays[month] {
		return 0, false, fmt.Errorf("invalid day %d of month %d", t.n, month)
	}
	return t.n, true, nil
}

//nolint:funlen,gocognit,nestif,revive // existing code over the size and complexity limits, reduced on its next change (#238)
func (p *ruleParser) dates(year int) ([]DateRange, error) {
	var out []DateRange
	for {
		if !p.isWord(monthNames) {
			return nil, errors.New("month expected")
		}
		m1 := p.month()
		d1, hasDay, err := p.day(m1)
		if err != nil {
			return nil, err
		}
		dr := DateRange{Year: year, From: m1*100 + max(d1, 1)}
		if hasDay {
			dr.To = dr.From
		} else {
			dr.To = m1*100 + monthDays[m1]
		}
		endYear := year
		if t := p.peek(); t != nil && t.kind == tDash {
			p.next()
			t = p.peek()
			switch {
			case t != nil && t.kind == tNum && len(t.text) == 4:
				if year == 0 || (t.n != year && t.n != year+1) {
					return nil, errors.New("year ranges are not supported")
				}
				endYear = t.n
				p.next()
				if !p.isWord(monthNames) {
					return nil, fmt.Errorf("month expected after %d", t.n)
				}
				fallthrough
			case p.isWord(monthNames):
				m2 := p.month()
				d2, ok, err := p.day(m2)
				if err != nil {
					return nil, err
				}
				if !ok {
					d2 = monthDays[m2]
				}
				dr.To = m2*100 + d2
			case t != nil && t.kind == tNum && hasDay:
				d2, _, err := p.day(m1)
				if err != nil {
					return nil, err
				}
				if d2 < d1 {
					return nil, fmt.Errorf("day range %d-%d runs backwards", d1, d2)
				}
				dr.To = m1*100 + d2
			default:
				return nil, errors.New("month or day expected after \"-\"")
			}
		}
		if year != 0 && (endYear > year) != (dr.To < dr.From) {
			return nil, errors.New("year ranges are not supported")
		}
		out = append(out, dr)
		if t := p.peek(); t == nil || t.kind != tComma || !p.commaThen(monthNames) {
			return out, nil
		}
		p.next()
	}
}

// commaThen reports whether the token after the current "," is one of names.
func (p *ruleParser) commaThen(names map[string]int) bool {
	if p.pos+1 >= len(p.toks) {
		return false
	}
	t := p.toks[p.pos+1]
	_, ok := names[strings.ToLower(t.text)]
	return t.kind == tWord && ok
}

//nolint:gocognit,revive // existing code over the size and complexity limits, reduced on its next change (#238)
func (p *ruleParser) weekdays(r *Rule) error {
	seen := map[int]bool{}
	for {
		switch {
		case p.isPH():
			p.next()
			r.PH = true
		case p.isWord(dayNames):
			d1 := dayNames[strings.ToLower(p.next().text)]
			d2 := d1
			if t := p.peek(); t != nil && t.kind == tDash {
				p.next()
				if !p.isWord(dayNames) {
					return errors.New("weekday expected after \"-\"")
				}
				d2 = dayNames[strings.ToLower(p.next().text)]
			}
			for d := d1; ; d = (d + 1) % 7 {
				if !seen[d] {
					seen[d] = true
					r.Days = append(r.Days, d)
				}
				if d == d2 {
					break
				}
			}
		default:
			return errors.New("weekday expected")
		}
		t := p.peek()
		if t == nil || t.kind != tComma {
			break
		}
		if p.pos+1 >= len(p.toks) || p.toks[p.pos+1].kind != tWord {
			break
		}
		next := strings.ToLower(p.toks[p.pos+1].text)
		if _, ok := dayNames[next]; !ok && next != "ph" {
			break
		}
		p.next()
	}
	if len(r.Days) == 7 && !r.PH {
		r.Days = nil
	}
	slices.Sort(r.Days)
	return nil
}

//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func (p *ruleParser) times() ([]Span, error) {
	var out []Span
	for {
		t := p.next()
		if t == nil || t.kind != tTime {
			return nil, errors.New("time expected")
		}
		if d := p.next(); d == nil || d.kind != tDash {
			if d != nil && d.text == "+" {
				return nil, errors.New("open ends (+) are not supported")
			}
			return nil, fmt.Errorf("time span expected after %s", t.text)
		}
		e := p.next()
		if e == nil || e.kind != tTime {
			if e != nil {
				return nil, p.unexpected(e)
			}
			return nil, errors.New("end time expected")
		}
		if t.n == 1440 {
			return nil, errors.New("a span cannot start at 24:00")
		}
		end := e.n
		if end <= t.n {
			end += 1440
		}
		if n := p.peek(); n != nil && n.text == "+" {
			return nil, errors.New("open ends (+) are not supported")
		}
		out = append(out, Span{t.n, end})
		if c := p.peek(); c == nil || c.kind != tComma || p.pos+1 >= len(p.toks) || p.toks[p.pos+1].kind != tTime {
			return out, nil
		}
		p.next()
	}
}

// HasPH reports whether any rule applies on public holidays.
func HasPH(rules []Rule) bool {
	for _, r := range rules {
		if r.PH {
			return true
		}
	}
	return false
}

// Schema returns the rules as schema.org openingHours values
// ("Mo-Fr 10:00-18:00"), or nil when they use more than weekdays and times
// (dates, holidays, closed days, comments), which schema.org cannot express
// in that property.
func Schema(rules []Rule) []string {
	var out []string
	for _, r := range rules {
		if len(r.Dates) > 0 || r.PH || r.Off || r.Unknown || r.Additional || r.Comment != "" || r.text == "" {
			return nil
		}
		if r.text == "24/7" {
			out = append(out, "Mo-Su")
			continue
		}
		out = append(out, r.text)
	}
	return out
}
