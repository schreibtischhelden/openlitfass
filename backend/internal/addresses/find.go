package addresses

import (
	"errors"
	"regexp"
	"strings"
	"unicode"

	"openlitfass/backend/internal/places"
)

var (
	// ErrNotFound means that no address of the index matches.
	ErrNotFound = errors.New("address not found")
	// ErrSeveral means that addresses in different places match.
	ErrSeveral = errors.New("address matches several places")
)

// Find returns the point of an address such as
// "Community centre, room 2, Musterstraße 4, 12345 Musterstadt".
//
// A postcode in the address must be one of the index. An address without any
// is looked up under all of them, as if it were in the area. One part of the
// address must start with the name of a street. With a house number the
// number must be known, without one the point is the middle of the street.
// An address that leads to different places leads nowhere: ErrSeveral.
func (x *Index) Find(address string) (Point, error) {
	if x == nil {
		return Point{}, ErrNotFound
	}
	text := places.Fold(address)
	postcodes := x.postcodesIn(text)
	if len(postcodes) == 0 {
		if otherPostcode.MatchString(text) {
			return Point{}, ErrNotFound
		}
		postcodes = x.postcodes
	}
	var numbered, middles []Point
	for _, part := range strings.FieldsFunc(text, isPartEnd) {
		name, rest, ok := x.splitStreet(part)
		if !ok {
			continue
		}
		numbers := houseNumbers(rest, postcodes)
		if len(numbers) > 0 {
			p, err := x.house(name, numbers, postcodes)
			if err != nil {
				return Point{}, err
			}
			numbered = append(numbered, p)
		} else if withoutPostcodes(rest, postcodes) {
			middles = append(middles, x.middles(name, postcodes)...)
		}
	}
	if len(numbered) > 0 {
		return common(numbered)
	}
	return common(middles)
}

// otherPostcode matches what is too long for a house number: most likely a
// postcode that is not in the index, so the address is in another town.
var otherPostcode = regexp.MustCompile(`\d{4}`)

// isPartEnd reports whether r separates the parts of an address.
func isPartEnd(r rune) bool { return strings.ContainsRune(",;|()\n\r\t·•", r) }

// postcodesIn returns the postcodes of the index that text names.
func (x *Index) postcodesIn(text string) map[string]bool {
	found := map[string]bool{}
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if x.postcodes[word] {
			found[word] = true
		}
	}
	return found
}

// splitStreet returns the streets whose name part starts with, the longest
// name if there are several ("Straße 12" and "Straße 12 A"), and what
// follows the name.
func (x *Index) splitStreet(part string) (streets []int, rest string, ok bool) {
	words := wordsOf(part)
	for n := len(words); n > 0; n-- {
		if streets := x.byKey[keyOf(words[:n])]; len(streets) > 0 {
			return streets, part[words[n-1].end:], true
		}
	}
	return nil, "", false
}

// house returns the point of the first of numbers that is known.
func (x *Index) house(streets []int, numbers []string, postcodes map[string]bool) (Point, error) {
	for _, number := range numbers {
		var points []Point
		for _, i := range streets {
			for postcode, known := range x.Streets[i].Numbers {
				if p, ok := known[number]; ok && (postcode == "" || postcodes[postcode]) {
					points = append(points, p)
				}
			}
		}
		if len(points) > 0 {
			return common(points)
		}
	}
	return Point{}, ErrNotFound
}

// middles returns the middles of the streets that have one of postcodes, or
// that have no house numbers to tell their postcode.
func (x *Index) middles(streets []int, postcodes map[string]bool) []Point {
	var points []Point
	for _, i := range streets {
		s := x.Streets[i]
		if s.Middle == nil {
			continue
		}
		fits := len(s.Numbers) == 0
		for postcode := range s.Numbers {
			fits = fits || postcode == "" || postcodes[postcode]
		}
		if fits {
			points = append(points, *s.Middle)
		}
	}
	return points
}

// houseNumber matches the number at the start of what follows a street:
// "4", "4a", "4 a", "nr. 4", "4-6", "4 / 2nd floor".
var houseNumber = regexp.MustCompile(`^[\s.]*(?:nr\.?\s*)?(\d+)(?:\s?([a-z])\b|\b)(?:\s*[-–/+]\s*(\d+)(?:\s?([a-z])\b|\b))?`)

// houseNumbers returns the house numbers to look for in rest, the best one
// first: "4a", then the house 4 it belongs to, then the end of a range.
func houseNumbers(rest string, postcodes map[string]bool) []string {
	m := houseNumber.FindStringSubmatch(rest)
	if len(m) == 0 || postcodes[m[1]] {
		return nil
	}
	var numbers []string
	add := func(number, letter string) {
		if number == "" || postcodes[number] {
			return
		}
		if letter != "" {
			numbers = append(numbers, number+letter)
		}
		numbers = append(numbers, number)
	}
	add(m[1], m[2])
	if strings.ContainsAny(m[0], "-–") {
		add(m[3], m[4])
	}
	return numbers
}

// withoutPostcodes reports whether rest names at most a postcode with its
// town. Other words after the name of a street ("Ecke …", "Bahnhof") may mean
// another place.
func withoutPostcodes(rest string, postcodes map[string]bool) bool {
	words := wordsOf(rest)
	return len(words) == 0 || postcodes[words[0].text]
}

// word is a run of letters or a run of digits, ending at byte end.
type word struct {
	text  string
	end   int
	digit bool
}

func wordsOf(folded string) []word {
	var words []word
	start := -1
	var digit bool
	finish := func(end int) {
		if start >= 0 {
			words = append(words, word{text: folded[start:end], end: end, digit: digit})
			start = -1
		}
	}
	for i, r := range folded {
		isDigit := unicode.IsDigit(r)
		if !isDigit && !unicode.IsLetter(r) {
			finish(i)
			if r == '.' && len(words) > 0 && words[len(words)-1].end == i {
				words[len(words)-1] = spelledOut(words[len(words)-1])
			}
			continue
		}
		if start >= 0 && digit != isDigit {
			finish(i)
		}
		if start < 0 {
			start, digit = i, isDigit
		}
	}
	finish(len(folded))
	return words
}

// spelledOut replaces an abbreviation that ends with a full stop, which then
// belongs to the word.
func spelledOut(w word) word {
	w.end++
	if stem, ok := strings.CutSuffix(w.text, "pl"); ok {
		w.text = stem + "platz"
	}
	return w
}

// keyOf joins words to the form streets are compared in: without spaces and
// hyphens, "str" and "st" spelled out. Numbers next to each other stay apart.
func keyOf(words []word) string {
	var key strings.Builder
	for i, w := range words {
		text := w.text
		if stem, ok := strings.CutSuffix(text, "str"); ok {
			text = stem + "strasse"
		}
		if text == "st" {
			text = "sankt"
		}
		if i > 0 && w.digit && words[i-1].digit {
			key.WriteByte('-')
		}
		key.WriteString(text)
	}
	return key.String()
}

// streetKey is the key of the name of a street.
func streetKey(name string) string { return keyOf(wordsOf(places.Fold(name))) }
