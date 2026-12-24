package mapping

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"

	"openlitfass/backend/internal/model"
)

// PriceRule maps a source's price representation onto model.Price.
type PriceRule struct {
	// AmountPath resolves a numeric price in euros. Missing or 0 means free
	// unless FreePath overrides that.
	AmountPath string `json:"amountPath,omitempty"`
	// FreePath, if set, resolves an explicit boolean and takes precedence
	// over the amounts, unlabelled or labelled: true is free; any other value
	// means not free, so without a price it is unknown. Where the path
	// doesn't resolve, the rule works as without it.
	FreePath string `json:"freePath,omitempty"`
	// UnknownIfMissing: when AmountPath doesn't resolve at all, the price
	// is unknown ({free: false, amount: null}, nothing shown in the
	// frontend) instead of the default "missing = kostenlos". For sources
	// that omit the price when they don't know it, not when it's free.
	UnknownIfMissing bool `json:"unknownIfMissing,omitempty"`
	// AmountRegex, if set, pulls the amount out of the text at AmountPath
	// (same rules as FieldRule.Regex), e.g. from a description:
	// `(?i)eintritt\W{0,3}(frei)|(\d+(?:,\d+)?)\s*€`. A result that isn't
	// a number ("frei") counts as 0 = free; no match counts as missing.
	AmountRegex string `json:"amountRegex,omitempty"`
	// AdvancePath and DoorPath resolve the advance-sale (Vorverkauf) and
	// box-office (Abendkasse) price, AdvanceRegex and DoorRegex pull them
	// out of text like AmountRegex. Labelled prices win over AmountPath: a
	// mapping that sets both kinds gets a warning per run (MixesKinds) and
	// AmountPath is ignored. A price of 0 next to a positive one means "not
	// given"; only when every price found is 0 is the event free. A value
	// that isn't a number counts as missing, unless a regex extracted it
	// ("frei" counts as 0).
	AdvancePath  string `json:"advancePath,omitempty"`
	AdvanceRegex string `json:"advanceRegex,omitempty"`
	DoorPath     string `json:"doorPath,omitempty"`
	DoorRegex    string `json:"doorRegex,omitempty"`

	// amountRe, advanceRe and doorRe are the regexes compiled by
	// Rules.Compile.
	amountRe, advanceRe, doorRe *regexp.Regexp
}

// Labelled reports whether the rule maps an advance or a door price.
func (r PriceRule) Labelled() bool { return r.AdvancePath != "" || r.DoorPath != "" }

// MixesKinds reports whether the rule maps the unlabelled amount next to an
// advance or door price; the labelled prices win.
func (r PriceRule) MixesKinds() bool { return r.Labelled() && r.AmountPath != "" }

func (r PriceRule) resolve(item interface{}) model.Price {
	if r.FreePath != "" && Bool(item, r.FreePath) {
		return model.Price{Free: true}
	}
	var p model.Price
	if r.Labelled() {
		p = r.resolveLabelled(item)
	} else {
		p = r.resolveAmount(item)
	}
	if p.Free && r.FreePath != "" && hasValue(item, r.FreePath) { // the source says it isn't free, without a price
		return model.Price{}
	}
	return p
}

// resolveAmount infers the price without a kind from the amount.
func (r PriceRule) resolveAmount(item interface{}) model.Price {
	if r.amountRe != nil && r.AmountPath != "" {
		v := RegexValue(r.amountRe, String(item, r.AmountPath))
		if v == "" {
			if r.UnknownIfMissing {
				return model.Price{Free: false, Amount: nil}
			}
			return model.Price{Free: true, Amount: nil}
		}
		amount, _ := strconv.ParseFloat(strings.Replace(v, ",", ".", 1), 64)
		return amountPrice(amount)
	}
	if r.UnknownIfMissing && r.AmountPath != "" && String(item, r.AmountPath) == "" {
		return model.Price{Free: false, Amount: nil}
	}
	if r.AmountPath == "" {
		return model.Price{Free: true, Amount: nil}
	}
	return amountPrice(Float(item, r.AmountPath))
}

// amountPrice is the price for one amount read from a source: 0 is free, a
// non-finite number is no amount (unknown).
func amountPrice(amount float64) model.Price {
	switch {
	case nonFinite(amount):
		return model.Price{}
	case amount == 0:
		return model.Price{Free: true}
	}
	return model.Price{Amount: &amount}
}

// nonFinite reports NaN and the infinities. strconv.ParseFloat reads them from
// text such as "NaN" or "1e999", but encoding/json cannot write them, so one
// in an event would fail events.json as a whole.
func nonFinite(f float64) bool { return math.IsNaN(f) || math.IsInf(f, 0) }

func (r PriceRule) resolveLabelled(item interface{}) model.Price {
	adv, advFound, advBad := labelledAmount(item, r.AdvancePath, r.advanceRe)
	door, doorFound, doorBad := labelledAmount(item, r.DoorPath, r.doorRe)
	var p model.Price
	if advFound && adv > 0 {
		p.Advance = &adv
	}
	if doorFound && door > 0 {
		p.Door = &door
	}
	switch {
	case p.Labelled():
		return p
	case (advFound && adv == 0) || (doorFound && door == 0):
		return model.Price{Free: true}
	case r.UnknownIfMissing || advBad || doorBad:
		return model.Price{}
	}
	return model.Price{Free: true}
}

// hasValue reports whether path resolves to a value.
func hasValue(item interface{}, path string) bool {
	_, ok := Get(item, path)
	return ok
}

// labelledAmount resolves one advance or door price; found is false when the
// path or the regex yields nothing, or a value without regex isn't a number.
// A non-finite number is not found either, but reported as bad.
func labelledAmount(item interface{}, path string, re *regexp.Regexp) (amount float64, found, bad bool) {
	amount, found = rawLabelledAmount(item, path, re)
	if nonFinite(amount) {
		return 0, false, true
	}
	return amount, found, false
}

func rawLabelledAmount(item interface{}, path string, re *regexp.Regexp) (amount float64, found bool) {
	if path == "" {
		return 0, false
	}
	if re != nil {
		v := strings.TrimSpace(RegexValue(re, String(item, path)))
		if v == "" {
			return 0, false
		}
		amount, _ = parseAmountText(v) // "frei" counts as 0
		return amount, true
	}
	v, ok := Get(item, path)
	if !ok {
		return 0, false
	}
	switch t := v.(type) {
	case float64:
		return t, true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		return parseAmountText(t)
	}
	return 0, false
}

// parseAmountText reads a decimal number, with a decimal comma or point.
// Unlike strconv.ParseFloat it refuses hex floats ("0x1p4") and digit
// separators, which no page means as a price.
func parseAmountText(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if strings.ContainsAny(s, "xX_") {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	return f, err == nil
}
