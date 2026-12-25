// Package langtag checks and compares language tags such as "de" or "de-AT".
package langtag

import (
	"errors"
	"regexp"
	"strings"
)

// shape is that of the BCP 47 tags in use: a language of two or three
// letters, optionally followed by script, region or variants.
var shape = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

// Parse checks a language tag and returns it without surrounding spaces.
func Parse(s string) (string, error) {
	if s = strings.TrimSpace(s); !shape.MatchString(s) {
		return "", errors.New(`want a language tag such as "en", "de" or "de-AT"`)
	}
	return s, nil
}

// Base is the primary subtag of a tag, in lower case: "de" for "de-AT".
func Base(tag string) string {
	base, _, _ := strings.Cut(tag, "-")
	return strings.ToLower(base)
}

// Same reports whether two tags name the same language, whatever the region.
func Same(a, b string) bool { return Base(a) == Base(b) }
