package httpfetch

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"openlitfass/backend/internal/textclean"
)

// productToken is the name openLitfass sends in its User-Agent and looks
// for in robots.txt groups (RFC 9309 matches it case-insensitively).
const productToken = "openLitfass"

// projectURL tells site operators where to find out who is fetching.
const projectURL = "https://openlitfass.org"

// maxContactLength limits the contact in bytes: ample for the address of a
// site or a mailbox, and it keeps the header far below what servers accept.
const maxContactLength = 200

// ProjectUserAgent is the User-Agent without the instance part, for
// requests to the openLitfass project itself (update check): the project
// has no need to learn which instance is asking.
func ProjectUserAgent(version string) string {
	return buildUserAgent(version, "")
}

func buildUserAgent(version, contact string) string {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		version = "dev"
	}
	comment := "+" + projectURL
	// Whoever builds a client without the settings package is held to the
	// same rule.
	if c := strings.TrimSpace(contact); CheckContact(c) == nil {
		comment += "; +" + c
	}
	return productToken + "/" + version + " (" + comment + ")"
}

// CheckContact reports why contact must not go into the User-Agent, or nil.
// Accepted is an http or https URL with a host and no user information, or a
// mailto address with an "@", of at most maxContactLength bytes. Whitespace,
// invisible characters, brackets, ";" and "\\" are refused: they could end or
// extend the header's comment, or pass the contact off as another product.
// The error does not repeat contact.
func CheckContact(contact string) error {
	if len(contact) > maxContactLength {
		return fmt.Errorf("longer than %d bytes", maxContactLength)
	}
	refused := func(r rune) bool {
		return !unicode.IsPrint(r) || unicode.IsSpace(r) || strings.ContainsRune(`()[]{}<>;\`, r)
	}
	if contact == "" || strings.ContainsFunc(contact, refused) || textclean.SafeLinkOrMailto(contact) != contact || !completeContact(contact) {
		return errors.New(`want an http:// or https:// URL or a mailto: address, without spaces, brackets, semicolons or backslashes`)
	}
	return nil
}

// completeContact reports whether contact names what it needs to: a host for
// a URL (a port alone is not one), a mailbox and a domain for a mailto link.
func completeContact(contact string) bool {
	u, err := url.Parse(contact)
	if err != nil {
		return false
	}
	if u.Scheme != "mailto" {
		return u.Hostname() != ""
	}
	address := u.Opaque
	at := strings.LastIndex(address, "@")
	return at > 0 && at < len(address)-1
}
