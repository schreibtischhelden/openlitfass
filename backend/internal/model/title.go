package model

import (
	"regexp"
	"strings"
)

var (
	bracketHintRe = regexp.MustCompile(`\[[^\]]*\]`)
	nonWordRe     = regexp.MustCompile(`[^a-z0-9]+`)
	foldReplacer  = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e", "á", "a", "à", "a", "ó", "o", "í", "i")
)

// NormalizeTitle reduces a title to what identifies the event for matching:
// lower case, umlauts folded, hints in square brackets ("[AUSVERKAUFT!]",
// "[ZUSATZTERMIN]") dropped, punctuation and quotes removed. Only used for
// matching - the displayed title stays exactly as the source wrote it.
func NormalizeTitle(title string) string {
	s := strings.ToLower(title)
	s = bracketHintRe.ReplaceAllString(s, " ")
	s = foldReplacer.Replace(s)
	s = nonWordRe.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}
