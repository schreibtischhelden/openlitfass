package textclean

import (
	"net/url"
	"strings"
	"testing"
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

// FuzzSanitise checks the helpers writer.WriteWith applies to every event: no
// control characters survive, clean text is returned unchanged, and a URL
// is kept only as a plain http(s) URL or mailto address.
func FuzzSanitise(f *testing.F) {
	for _, s := range textSeeds {
		f.Add(s)
	}
	for _, s := range []string{
		"https://musterstadt.test/termin?id=1", "http://musterstadt.test", "mailto:info@musterstadt.test",
		"javascript:alert(1)", "JAVASCRIPT:alert(1)", "data:text/html,<script>", "//musterstadt.test", "/pfad",
		"https://a.example/x\r\nX-INJECTED:1", "https://a.example/a b", "java\tscript:x", " https://a.example ",
		"https://", "https://a.example/%zz", "https://[::1", "mailto:",
		"https://user:pass@musterstadt.test/x", "https://termine.musterstadt.test@evil.example/", "https://@musterstadt.test/",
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
		checkSafeURL(t, SafeURL(s), false)
		checkSafeURL(t, SafeLinkOrMailto(s), true)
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
