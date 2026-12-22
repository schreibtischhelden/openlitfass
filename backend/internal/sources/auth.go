package sources

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// A publisher may grant access to a restricted feed with credentials
// (source config "authEnv"). They come from the environment only, never
// from a file of the instance, and the transport adds them to a request
// only if it goes over https to the exact host and port of the source's
// url (httpfetch.Credentials).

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
	return s.inner.Fetch(httpfetch.WithCredentials(ctx, c))
}

func (s *authSource) credentials() (*httpfetch.Credentials, error) {
	if err := config.ValidateAuthEnv(s.env, s.rawURL); err != nil {
		return nil, err
	}
	value := s.getenv(s.env)
	if value == "" {
		return nil, fmt.Errorf("credentials: environment variable %s is not set or empty; the source is not fetched without them", s.env)
	}
	u, _ := url.Parse(s.rawURL) // ValidateAuthEnv parsed it
	c, err := httpfetch.NewCredentials(s.env, value, u)
	if err != nil {
		return nil, fmt.Errorf("credentials in %s: %w", s.env, err)
	}
	return c, nil
}

// logMissingAuth logs an error for a source whose authEnv variable is unset
// or empty and reports whether it did. sources.All calls it for every
// source at every run, so the start of fetch and serve and each later run
// name the source and the variable instead of leaving only the failed
// fetch ("source failed", status.lastError). The source still fails
// without a request (authSource).
func logMissingAuth(l *slog.Logger, c config.SourceConfig, getenv func(string) string) bool {
	if c.AuthEnv == "" || getenv(c.AuthEnv) != "" {
		return false
	}
	logging.OrDiscard(l).Error("authEnv variable not set or empty, source not fetched", slog.String("source", c.Name), slog.String("env", c.AuthEnv))
	return true
}
