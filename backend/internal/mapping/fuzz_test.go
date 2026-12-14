package mapping

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// hasControl reports whether s contains a control character or a line
// ending other than the allowed ones.
func hasControl(s, allowed string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return (unicode.IsControl(r) || r == 0x2028 || r == 0x2029) && !strings.ContainsRune(allowed, r)
	}) >= 0
}

var textSeeds = []string{
	"", "  Konzert  im  Park ", "Cali\u00adga\u00adri\u00adplatz", "a&amp;b &lt;i&gt; &#x26;",
	"<p>Eins</p><p>Zwei<br>Drei</p>", "<b>fett</b>\r\n\r\n\r\nnach\tTab", "\u200b\ufeff", "<<<>>>",
	"&", "&#;", "&#99999999;", strings.Repeat("Wort ", 400), "\xff\xfe",
	"a\rX-INJECTED:1", "a\x00b\x1b[0m\x7f", "eins zwei\u0085drei&#13;vier&#0;", "<p>a\rb</p>\x0b\x0c",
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
		if hasControl(got, "") {
			t.Errorf("CleanText(%q) = %q: control character left", s, got)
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
		if hasControl(got, "\n") {
			t.Errorf("CleanMultiline(%q) = %q: control character other than a line feed left", s, got)
		}
		if n := utf8.RuneCountInString(got); n > MaxDescriptionRunes+2 {
			t.Errorf("CleanMultiline: %d runes, cap is %d", n, MaxDescriptionRunes)
		}
	})
}

// FuzzSanitise checks the helpers writer.Write applies to every event: no
// control characters survive, clean text is returned unchanged, and a URL
// is kept only as a plain http(s) URL or mailto address.
func FuzzSanitise(f *testing.F) {
	for _, s := range textSeeds {
		f.Add(s)
	}
	for _, s := range []string{
		"https://example.org/termin?id=1", "http://example.org", "mailto:info@example.org",
		"javascript:alert(1)", "JAVASCRIPT:alert(1)", "data:text/html,<script>", "//example.org", "/pfad",
		"https://a.example/x\r\nX-INJECTED:1", "https://a.example/a b", "java\tscript:x", " https://a.example ",
		"https://", "https://a.example/%zz", "https://[::1", "mailto:",
		"https://user:pass@example.org/x", "https://weissens.ee@evil.example/", "https://@example.org/",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		single, multi := SingleLine(s), MultiLine(s)
		if hasControl(single, "") {
			t.Errorf("SingleLine(%q) = %q: control character left", s, single)
		}
		if hasControl(multi, "\n") {
			t.Errorf("MultiLine(%q) = %q: control character other than a line feed left", s, multi)
		}
		if !hasControl(s, "") && (single != s || multi != s) {
			t.Errorf("clean text %q changed: %q / %q", s, single, multi)
		}
		for _, mailto := range []bool{false, true} {
			checkSafeURL(t, SafeURL(s, mailto), mailto)
		}
	})
}

func checkSafeURL(t *testing.T, got string, mailto bool) {
	t.Helper()
	if got == "" {
		return
	}
	lower := strings.ToLower(got)
	ok := strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		(mailto && strings.HasPrefix(lower, "mailto:"))
	if !ok {
		t.Errorf("SafeURL kept %q: scheme not allowed", got)
	}
	if hasControl(got, "") || strings.IndexFunc(got, unicode.IsSpace) >= 0 {
		t.Errorf("SafeURL kept %q: whitespace or control character inside", got)
	}
	if u, err := url.Parse(got); err == nil && u.User != nil {
		t.Errorf("SafeURL kept %q: user information", got)
	}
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
		for _, s := range []string{ev.Title, ev.Category, ev.Location.Address} {
			if hasControl(s, "") {
				t.Errorf("control character in %q", s)
			}
		}
		if hasControl(ev.Description, "\n") {
			t.Errorf("control character in description %q", ev.Description)
		}
		checkSafeURL(t, ev.URL, true)
		checkSafeURL(t, ev.Image, false)
		if ev.Price.Free && ev.Price.Amount != nil {
			t.Errorf("free price with amount %v", *ev.Price.Amount)
		}
	})
}
