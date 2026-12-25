// Package textclean turns text and links from foreign feeds, APIs and
// hand-written files into plain values that are safe to store and publish:
// HTML and entities removed, control characters and odd line endings
// handled, URLs limited to http(s) and mailto. Escaping for the log is a
// different job, done by the log handlers (see package logging).
package textclean

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxDescriptionRunes caps Event.Description. Some sources (WordPress
// event plugins especially) ship the full article body; the frontend only
// needs enough to decide whether to click through to the source.
const MaxDescriptionRunes = 1200

// maxRawFieldBytes is how much of a raw field value is cleaned at all. A
// value of many megabytes would be copied several times on the way to
// plain text, only to be cut afterwards; no field of an event needs more
// than this, markup included.
const maxRawFieldBytes = 256 << 10

// capRaw cuts s to maxRawFieldBytes, at a character boundary.
func capRaw(s string) string {
	if len(s) <= maxRawFieldBytes {
		return s
	}
	cut := maxRawFieldBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

var (
	// In HTML input, the end of a block becomes a paragraph break and <br>
	// a line break before all tags are stripped, so paragraphs survive (the
	// frontend renders descriptions with white-space: pre-line). Raw
	// newlines in HTML are just whitespace.
	blockEndRe   = regexp.MustCompile(`(?i)<\s*(/p|/div|/li|/h[1-6]|/tr|/ul|/ol|/blockquote)\s*>`)
	lineBreakRe  = regexp.MustCompile(`(?i)<\s*br\s*/?\s*>`)
	looksHTMLRe  = regexp.MustCompile(`(?i)<\s*/?\s*(p|br|div|li|ul|ol|h[1-6]|strong|em|b|i|a|span|tr|td|blockquote)\b[^>]*>`)
	tagRe        = regexp.MustCompile(`<[^>]*>`)
	spacesRe     = regexp.MustCompile(`[ \t\f\v\x{00A0}]+`)
	blankLinesRe = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

// CleanText turns a possibly HTML-encoded string from a feed or API into
// plain text: tags removed, entities decoded (&#8211; -> –, &amp; -> &),
// soft hyphens and zero-width characters dropped, whitespace collapsed to
// single spaces. Used for every single-line field (title, organizer,
// location, ...). Only the first maxRawFieldBytes of s are looked at.
//
// Applied unconditionally to rss/json sources: Event fields are plain text
// by contract (the frontend inserts them via textContent/escaping), so a
// literal "<" in a title is the only thing lost, while HTML-in-the-feed is
// common.
func CleanText(s string) string {
	if s == "" {
		return s
	}
	s = capRaw(s)
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = stripInvisible(s)
	s = spacesRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

// CleanMultiline is CleanText for descriptions: like CleanText, but
// paragraph and line breaks are kept (at most one blank line in a row) and
// the result is capped at MaxDescriptionRunes with an ellipsis.
func CleanMultiline(s string) string {
	if s == "" {
		return s
	}
	s = normaliseLineEnds(capRaw(s))
	if looksHTMLRe.MatchString(s) {
		s = strings.ReplaceAll(s, "\n", " ")
		s = blockEndRe.ReplaceAllString(s, "\n\n")
		s = lineBreakRe.ReplaceAllString(s, "\n")
	}
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = stripInvisible(s)
	s = normaliseLineEnds(s) // an entity can bring in a CR again
	s = spacesRe.ReplaceAllString(s, " ")

	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	s = strings.Join(lines, "\n")
	s = blankLinesRe.ReplaceAllString(s, "\n\n")
	s = strings.TrimSpace(s)
	return Truncate(s, MaxDescriptionRunes)
}

// stripInvisible removes soft hyphens (U+00AD, e.g. "Cali­ga­ri­platz") and
// zero-width characters that some CMSs insert for hyphenation/layout, and
// control characters (NUL, ESC, ...). Whitespace control characters (line
// breaks, tabs) stay; the callers collapse them.
func stripInvisible(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case 0x00AD, 0x200B, 0x200C, 0x200D, 0x2060, 0xFEFF:
			return -1
		}
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// Truncate cuts s to at most limit runes, preferring the last word
// boundary, and appends " …" if anything was cut.
func Truncate(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)[:limit]
	cut := string(r)
	if i := strings.LastIndexAny(cut, " \n"); i > limit/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " \n,;:.-–") + " …"
}

func isLineEnd(r rune) bool {
	return r == '\r' || r == 0x0085 || r == 0x2028 || r == 0x2029
}

// normaliseLineEnds turns every line ending other than "\n" (CRLF, a bare
// CR, NEL, the Unicode line and paragraph separators) into "\n".
func normaliseLineEnds(s string) string {
	if strings.IndexFunc(s, isLineEnd) < 0 {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if isLineEnd(r) {
			return '\n'
		}
		return r
	}, s)
}

// SingleLine makes s safe for a single-line event field without touching
// its wording: line endings and other whitespace control characters become
// a space, every other control character is dropped. It is the minimum that
// writer.WriteWith guarantees for fields that did not pass through CleanText
// (inbox files, events carried over from an earlier run): consumers of
// data/events.json such as the iCalendar export write these values into
// line-based formats.
func SingleLine(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || isLineEnd(r) }) < 0 {
		return s
	}
	s = strings.Map(func(r rune) rune {
		switch {
		case isLineEnd(r), unicode.IsControl(r) && unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// MultiLine is SingleLine for descriptions: "\n" stays, every other line
// ending becomes "\n".
func MultiLine(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return r != '\n' && (unicode.IsControl(r) || isLineEnd(r)) }) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case unicode.IsControl(r) && unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, normaliseLineEnds(s))
}

// SafeURL returns raw, trimmed, if it is an absolute http or https URL with
// a host and no user information and contains no whitespace or control
// characters; otherwise "". A link such as "https://termine.musterstadt.example@evil.example/"
// reads like the instance's own address, and credentials in a feed's link
// would be published; such a link is dropped rather than stripped, as the
// rest of it cannot be trusted either. URLs come from foreign feeds: a
// "javascript:" or "data:" link, or one carrying a line break, must not
// reach data/events.json, where the front end, the static pages, the
// iCalendar export and third parties read it.
func SafeURL(raw string) string {
	s, u := checkURL(raw)
	if u == nil || u.Scheme == "mailto" {
		return ""
	}
	return s
}

// SafeLinkOrMailto is SafeURL that also accepts a mailto address, for an
// event's link (an image is never a mailto address).
func SafeLinkOrMailto(raw string) string {
	s, u := checkURL(raw)
	if u == nil {
		return ""
	}
	return s
}

// checkURL trims raw and parses it. It returns the parsed URL only if the
// trimmed string contains no whitespace or control characters and is an
// http or https URL with a host and no user information, or a mailto
// address; otherwise nil.
func checkURL(raw string) (string, *url.URL) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return "", nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", nil
	}
	switch u.Scheme {
	case "http", "https":
		if u.Host == "" || u.User != nil {
			return "", nil
		}
	case "mailto":
		if u.Opaque == "" {
			return "", nil
		}
	default:
		return "", nil
	}
	return s, u
}
