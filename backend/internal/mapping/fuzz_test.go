package mapping

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var textSeeds = []string{
	"", "  Konzert  im  Park ", "Cali\u00adga\u00adri\u00adplatz", "a&amp;b &lt;i&gt; &#x26;",
	"<p>Eins</p><p>Zwei<br>Drei</p>", "<b>fett</b>\r\n\r\n\r\nnach\tTab", "\u200b\ufeff", "<<<>>>",
	"&", "&#;", "&#99999999;", strings.Repeat("Wort ", 400), "\xff\xfe",
}

// FuzzCleanText checks the single-line cleaner on feed text with HTML,
// entities and odd whitespace.
func FuzzCleanText(f *testing.F) {
	for _, s := range textSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := CleanText(s)
		if strings.ContainsAny(got, "\n\r\t") || strings.Contains(got, "  ") {
			t.Errorf("CleanText(%q) = %q: line break, tab or double space left", s, got)
		}
		if got != strings.TrimSpace(got) {
			t.Errorf("CleanText(%q) = %q: not trimmed", s, got)
		}
	})
}

// FuzzCleanMultiline checks the description cleaner: at most one blank
// line in a row and the length cap.
func FuzzCleanMultiline(f *testing.F) {
	for _, s := range textSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := CleanMultiline(s)
		if strings.Contains(got, "\n\n\n") {
			t.Errorf("CleanMultiline(%q) = %q: more than one blank line", s, got)
		}
		if got != strings.TrimSpace(got) {
			t.Errorf("CleanMultiline(%q) = %q: not trimmed", s, got)
		}
		if n := utf8.RuneCountInString(got); n > MaxDescriptionRunes+2 {
			t.Errorf("CleanMultiline: %d runes, cap is %d", n, MaxDescriptionRunes)
		}
	})
}

// FuzzRegexValue applies source-written regexes to fetched text.
func FuzzRegexValue(f *testing.F) {
	f.Add(`Beginn (?P<value>\d{2}:\d{2})`, "Einlass 18:00, Beginn 19:00")
	f.Add(`(\d+)\s*€|Eintritt (frei)`, "Eintritt frei")
	f.Add(`(a)|(b)`, "ab")
	f.Add(`x*`, "")
	f.Fuzz(func(_ *testing.T, expr, s string) {
		re, err := regexp.Compile(expr)
		if err != nil {
			return
		}
		_ = RegexValue(re, s)
	})
}

// FuzzBuildEvent maps an arbitrary JSON item (as a JSON or RSS source
// delivers it) through a mapping that uses paths, a template, a regex and
// a time layout.
func FuzzBuildEvent(f *testing.F) {
	f.Add(`{"title":"Lesung","start":"2026-12-04T19:00:00+01:00","venue":{"address":"Musterweg 1","zip":"13086"},"price":"12,50 €","tags":["a"]}`, "RFC3339")
	f.Add(`{"title":"<b>Fest</b>","start":"4. Dezember 19:00","price":"frei"}`, "2. January 15:04")
	f.Add(`{"title":["x","y"],"start":"Fri, 04 Dec 2026 19:00:00 +0100","price":3}`, "RFC1123Z")
	f.Add(`{"start":"2026-12-04","free":"true","cancelled":"abgesagt"}`, "2006-01-02|2006-01-02 15:04")
	f.Add(`[]`, "")
	f.Add(`null`, "")
	f.Add(`{"venue":{"address":null},"tags":{"0":1}}`, "15:04")
	m := SourceMapping{
		SourceID:        FieldRule{Path: "id"},
		Title:           FieldRule{Path: "title"},
		Description:     FieldRule{Path: "description", Default: "keine"},
		Category:        FieldRule{Path: "tags.0"},
		LocationAddress: FieldRule{Template: "{venue.address}, {venue.zip} {venue.city}"},
		Image:           FieldRule{Path: "image.url"},
		Price:           PriceRule{AmountPath: "price", AmountRegex: `(?i)(frei)|(\d+(?:,\d+)?)`},
		Cancelled:       BoolRule{Path: "cancelled", Equals: "abgesagt|cancelled"},
		FamilyFriendly:  BoolRule{Path: "free"},
	}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, item, layout string) {
		var node interface{}
		if err := json.Unmarshal([]byte(item), &node); err != nil {
			return
		}
		mm := m
		mm.Start = FieldRule{Path: "start", Format: layout}
		mm.End = FieldRule{Path: "end", Format: layout}
		ev := BuildEvent(node, &mm, "fuzz", now)
		if strings.ContainsAny(ev.Title, "\n\r") {
			t.Errorf("title with line break: %q", ev.Title)
		}
		if ev.Date != "" {
			if _, err := time.Parse("2006-01-02", ev.Date); err != nil {
				t.Errorf("date %q is not YYYY-MM-DD", ev.Date)
			}
		}
		if ev.Price.Free && ev.Price.Amount != nil {
			t.Errorf("free price with amount %v", *ev.Price.Amount)
		}
	})
}
