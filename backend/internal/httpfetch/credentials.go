package httpfetch

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
)

// A publisher may grant access to a restricted feed with credentials
// (source config "authEnv"). politeTransport.send adds them to a request
// only if it goes over https to the exact host and port of the source's
// url: a redirect or a collected link to another host - even to the "www."
// twin that checkFollowUp lets through - goes without them. A request with
// an Authorization header is never stored by the HTTP cache (cacheable),
// and the value appears in no error, log line or source status.

// Credentials are the contents of a source's authEnv variable, bound to
// the host of the source's url (WithCredentials).
type Credentials struct {
	env           string // the variable's name, for messages
	authorization string // the Authorization header value
	host          string // canonical host name of the source's url
	port          string // its effective port
}

// NewCredentials parses value, the contents of the environment variable
// env (see parseCredentials for the format), and binds it to the host and
// port of sourceURL. The errors never quote the value.
func NewCredentials(env, value string, sourceURL *url.URL) (*Credentials, error) {
	authorization, err := parseCredentials(value)
	if err != nil {
		return nil, err
	}
	return &Credentials{env: env, authorization: authorization, host: CanonicalHost(sourceURL.Hostname()), port: effectivePort(sourceURL)}, nil
}

// sendsTo reports whether c may go with a request to u: https, and the
// host and port of the source's url.
func (c *Credentials) sendsTo(u *url.URL) bool {
	return u.Scheme == "https" && CanonicalHost(u.Hostname()) == c.host && effectivePort(u) == c.port
}

// rejected is the error for a 401 or 403 answer to a request of a source
// with credentials: not a publisher's opt-out (BlockAuth) but a failure
// to fix, the credentials being wrong, expired or not sent to that host.
func (c *Credentials) rejected(u *url.URL, status string) error {
	if c.sendsTo(u) {
		return fmt.Errorf("%s: server answered %s: credentials rejected (from %s); check the value with the publisher", u.Redacted(), status, c.env)
	}
	return fmt.Errorf("%s: server answered %s; the credentials from %s are only sent to https://%s, not with this request",
		u.Redacted(), status, c.env, hostPort(c.host, c.port))
}

// b64token is a bearer token as RFC 6750 section 2.1 allows it.
var b64token = regexp.MustCompile(`^[A-Za-z0-9\-._~+/]+=*$`)

// parseCredentials turns the value of an authEnv variable into an
// Authorization header value: "basic:<user>:<password>" (RFC 7617; the
// password may contain ":") or "bearer:<token>" (RFC 6750); the scheme is
// case-insensitive. A trailing line break, as an editor or echo leaves
// it, is dropped. The errors never quote the value.
func parseCredentials(value string) (string, error) {
	value = strings.TrimRight(value, "\r\n")
	scheme, rest, ok := strings.Cut(value, ":")
	if !ok {
		return "", errors.New("no scheme: write basic:<user>:<password> or bearer:<token>")
	}
	switch {
	case strings.EqualFold(scheme, "basic"):
		user, password, ok := strings.Cut(rest, ":")
		if !ok || user == "" {
			return "", errors.New("basic needs basic:<user>:<password>")
		}
		if strings.ContainsFunc(rest, isControl) {
			return "", errors.New("user or password contains a control character")
		}
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password)), nil
	case strings.EqualFold(scheme, "bearer"):
		if !b64token.MatchString(rest) {
			return "", errors.New("bearer needs bearer:<token>, the token made of A-Z, a-z, 0-9 and -._~+/ (optionally ending in =)")
		}
		return "Bearer " + rest, nil
	}
	return "", errors.New("unknown scheme: write basic:<user>:<password> or bearer:<token>")
}

// isControl reports the characters this package keeps out of an HTTP header
// value: the ASCII control characters. That is narrower on purpose than
// unicode.IsControl, which textclean uses for event text: the C1 range is
// legal in a header value, and a password may contain it.
func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

// String names the variable the credentials came from; the value is never
// part of it, so %v and %s of a Credentials (or a struct holding one) leak
// nothing.
func (c *Credentials) String() string {
	if c == nil {
		return "no credentials"
	}
	return "credentials from " + c.env + " (redacted)"
}

// LogValue makes slog log the same redacted text as String.
func (c *Credentials) LogValue() slog.Value { return slog.StringValue(c.String()) }

// GoString keeps %#v from printing the fields.
func (c *Credentials) GoString() string { return c.String() }
