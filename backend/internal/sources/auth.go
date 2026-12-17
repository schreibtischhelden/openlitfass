package sources

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

// A publisher may grant access to a restricted feed with credentials
// (source config "authEnv"). They come from the environment only, never
// from a file of the instance, and politeTransport.send adds them to a
// request only if it goes over https to the exact host and port of the
// source's url: a redirect or a collected link to another host - even to
// the "www." twin that checkFollowUp lets through - goes without them.
// A request with an Authorization header is never stored by the HTTP
// cache (cacheable), and the value appears in no error, log line or
// source status.

// credentials are the contents of a source's authEnv variable, bound to
// the host of the source's url.
type credentials struct {
	env           string // the variable's name, for messages
	authorization string // the Authorization header value
	host          string // canonical host name of the source's url
	port          string // its effective port
}

type credentialsKey struct{}

// withCredentials marks ctx so that requests made with it carry c where
// c.sendsTo allows.
func withCredentials(ctx context.Context, c *credentials) context.Context {
	return context.WithValue(ctx, credentialsKey{}, c)
}

// credentialsFrom returns the credentials of the source ctx belongs to,
// or nil.
func credentialsFrom(ctx context.Context) *credentials {
	c, _ := ctx.Value(credentialsKey{}).(*credentials)
	return c
}

// sendsTo reports whether c may go with a request to u: https, and the
// host and port of the source's url.
func (c *credentials) sendsTo(u *url.URL) bool {
	return u.Scheme == "https" && canonicalHost(u.Hostname()) == c.host && effectivePort(u) == c.port
}

// rejected is the error for a 401 or 403 answer to a request of a source
// with credentials: not a publisher's opt-out (BlockAuth) but a failure
// to fix, the credentials being wrong, expired or not sent to that host.
func (c *credentials) rejected(u *url.URL, status string) error {
	if c.sendsTo(u) {
		return fmt.Errorf("%s: server answered %s: credentials rejected (from %s); check the value with the publisher", u.Redacted(), status, c.env)
	}
	return fmt.Errorf("%s: server answered %s; the credentials from %s are only sent to https://%s, not with this request",
		u.Redacted(), status, c.env, hostPort(c.host, c.port))
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}

func hostPort(host, port string) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port == "443" {
		return host
	}
	return host + ":" + port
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

// withAuth runs inner with the credentials of the variable c.AuthEnv.
// They are read at every fetch, so a changed secret needs no restart. If
// the variable is unset, empty or malformed the source fails without a
// request: it is never fetched without the credentials it was given.
func withAuth(inner Source, c config.SourceConfig) Source {
	return &authSource{inner: inner, env: c.AuthEnv, rawURL: c.URL, getenv: os.Getenv}
}

type authSource struct {
	inner  Source
	env    string
	rawURL string
	getenv func(string) string
}

func (s *authSource) Name() string { return s.inner.Name() }

func (s *authSource) Fetch(ctx context.Context) ([]model.Event, error) {
	c, err := s.credentials()
	if err != nil {
		return nil, err
	}
	return s.inner.Fetch(withCredentials(ctx, c))
}

func (s *authSource) credentials() (*credentials, error) {
	if err := config.ValidateAuthEnv(s.env, s.rawURL); err != nil {
		return nil, err
	}
	value := s.getenv(s.env)
	if value == "" {
		return nil, fmt.Errorf("credentials: environment variable %s is not set or empty; the source is not fetched without them", s.env)
	}
	authorization, err := parseCredentials(value)
	if err != nil {
		return nil, fmt.Errorf("credentials in %s: %w", s.env, err)
	}
	u, _ := url.Parse(s.rawURL) // ValidateAuthEnv parsed it
	return &credentials{env: s.env, authorization: authorization, host: canonicalHost(u.Hostname()), port: effectivePort(u)}, nil
}
