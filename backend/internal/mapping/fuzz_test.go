package mapping

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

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
//
//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func FuzzBuildEvent(f *testing.F) {
	f.Add(`{"title":"Lesung","start":"2026-12-04T19:00:00+01:00","venue":{"address":"Musterweg 1","zip":"13086"},"price":"12,50 €","tags":["a"]}`, "RFC3339")
	f.Add(`{"title":"<b>Fest</b>","start":"4. Dezember 19:00","price":"frei"}`, "2. January 15:04")
	f.Add(`{"title":["x","y"],"start":"Fri, 04 Dec 2026 19:00:00 +0100","price":3}`, "RFC1123Z")
	f.Add(`{"start":"2026-12-04","free":"true","cancelled":"abgesagt"}`, "2006-01-02|2006-01-02 15:04")
	f.Add(`[]`, "")
	f.Add(`null`, "")
	f.Add(`{"venue":{"address":null},"tags":{"0":1}}`, "15:04")
	f.Add(`{"title":"a\rb\u0000","description":"x\rBEGIN:VALARM","url":"javascript:alert(1)","image":{"url":"data:image/png;base64,AA"}}`, "")
	f.Add(`{"title":"x","url":"https://a.example/x\r\nX-INJECTED:1","image":{"url":"https://a.example/b.jpg"}}`, "")
	m := SourceMapping{
		SourceID:        FieldRule{Path: "id"},
		Title:           FieldRule{Path: "title"},
		Description:     FieldRule{Path: "description", Default: "keine"},
		Category:        FieldRule{Path: "tags.0"},
		LocationAddress: FieldRule{Template: "{venue.address}, {venue.zip} {venue.city}"},
		URL:             FieldRule{Path: "url"},
		Image:           FieldRule{Path: "image.url"},
		Price:           PriceRule{AmountPath: "price", AmountRegex: `(?i)(frei)|(\d+(?:,\d+)?)`},
		Cancelled:       BoolRule{Path: "cancelled", Equals: "abgesagt|cancelled"},
		FamilyFriendly:  BoolRule{Path: "free"},
	}
	if err := m.Compile(); err != nil {
		f.Fatal(err)
	}
	now := model.FixedClock(testClock.Loc, time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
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
		// The helpers of textclean return clean values unchanged, so a
		// difference means a control character or an unsafe URL got through.
		for _, s := range []string{ev.Title, ev.Category, ev.Location.Address} {
			if textclean.SingleLine(s) != s {
				t.Errorf("control character in %q", s)
			}
		}
		if textclean.MultiLine(ev.Description) != ev.Description {
			t.Errorf("control character in description %q", ev.Description)
		}
		if textclean.SafeURL(ev.URL, true) != ev.URL {
			t.Errorf("unsafe url %q", ev.URL)
		}
		if textclean.SafeURL(ev.Image, false) != ev.Image {
			t.Errorf("unsafe image url %q", ev.Image)
		}
		if ev.Price.Free && ev.Price.Amount != nil {
			t.Errorf("free price with amount %v", *ev.Price.Amount)
		}
	})
}
