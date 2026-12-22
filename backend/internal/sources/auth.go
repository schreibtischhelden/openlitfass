package sources

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// A publisher may grant access to a restricted feed with credentials
// (source config "authEnv"). They come from the environment or from a
// mounted secret file only, never from a file of the instance, and the
// transport adds them to a request only if it goes over https to the exact
// host and port of the source's url (httpfetch.Credentials).
//
// The variable named in authEnv holds the credentials. Alternatively
// "<authEnv>_FILE" names a file that holds them (Docker and Kubernetes
// secrets); the file must lie outside the instance directory, whose
// repository is public.

// fileEnvSuffix is appended to a source's authEnv to name the variable that
// points to the credentials file.
const fileEnvSuffix = "_FILE"

// errAuthNotSet means neither the authEnv variable nor its _FILE variant
// provides a value.
var errAuthNotSet = errors.New("not set or empty")

// withAuth runs inner with the credentials of c.AuthEnv (or its _FILE
// variant). They are read at every fetch: a secret file that was rotated is
// picked up without a restart (a variable cannot change without one). If
// they are unset, empty, unreadable or malformed the source fails without
// a request: it is never fetched without the credentials it was given.
// instanceDir is the instance directory the secret file must stay out of;
// empty skips that check.
func withAuth(inner Source, c config.SourceConfig, instanceDir string) Source {
	return &authSource{inner: inner, env: c.AuthEnv, rawURL: c.URL, instanceDir: instanceDir, getenv: os.Getenv}
}

type authSource struct {
	inner       Source
	env         string
	rawURL      string
	instanceDir string
	getenv      func(string) string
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
	value, origin, err := resolveSecret(s.env, s.getenv, s.instanceDir)
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(s.rawURL) // ValidateAuthEnv parsed it
	c, err := httpfetch.NewCredentials(origin, value, u)
	if err != nil {
		return nil, fmt.Errorf("credentials in %s: %w", origin, err)
	}
	return c, nil
}

// resolveSecret returns the credentials of the variable env or, if
// env+"_FILE" is set, of the file it names, and where they came from
// (variable name or file path) for error messages. The errors never quote
// the value. A missing variable and file wrap errAuthNotSet.
func resolveSecret(env string, getenv func(string) string, instanceDir string) (value, origin string, err error) {
	fileVar := env + fileEnvSuffix
	path := getenv(fileVar)
	direct := getenv(env)
	switch {
	case path != "" && direct != "":
		return "", "", fmt.Errorf("credentials: both %s and %s are set; set only one", env, fileVar)
	case path == "":
		if direct == "" {
			return "", "", fmt.Errorf("credentials: environment variable %s is %w (and %s is not set); the source is not fetched without them", env, errAuthNotSet, fileVar)
		}
		return direct, env, nil
	}
	if err := checkOutsideInstance(path, instanceDir); err != nil {
		return "", "", fmt.Errorf("credentials: %s: %w", fileVar, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err // the path is named separately, once
		}
		return "", "", fmt.Errorf("credentials: file %s (%s) cannot be read: %w", path, fileVar, err)
	}
	value = strings.TrimRight(string(b), " \t\r\n")
	if value == "" {
		return "", "", fmt.Errorf("credentials: file %s (%s) is %w; the source is not fetched without them", path, fileVar, errAuthNotSet)
	}
	return value, path, nil
}

// checkOutsideInstance refuses a secret file inside instanceDir, symbolic
// links resolved: instance repositories are public. A file that cannot be
// resolved is left to the read, which reports it.
func checkOutsideInstance(path, instanceDir string) error {
	if instanceDir == "" {
		return nil
	}
	dir, err := filepath.Abs(instanceDir)
	if err != nil {
		return nil
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	file, err := filepath.Abs(path)
	if err != nil {
		return nil
	}
	if r, err := filepath.EvalSymlinks(file); err == nil {
		file = r
	}
	if rel, err := filepath.Rel(dir, file); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("file %s lies inside the instance directory, which is public; mount the secret elsewhere", path)
	}
	return nil
}

// logMissingAuth logs an error for a source whose credentials cannot be
// resolved (variable and file unset or empty, both set, file inside the
// instance directory, unreadable file) and reports whether it did.
// sources.All calls it for every source at every run, so the start of fetch
// and serve and each later run name the source and the variable instead of
// leaving only the failed fetch ("source failed", status.lastError). A
// malformed value is not reported here, only by the fetch. The source
// still fails without a request (authSource). The value is never logged.
func logMissingAuth(l *slog.Logger, c config.SourceConfig, getenv func(string) string, instanceDir string) bool {
	if c.AuthEnv == "" {
		return false
	}
	_, _, err := resolveSecret(c.AuthEnv, getenv, instanceDir)
	if err == nil {
		return false
	}
	logging.OrDiscard(l).Error("credentials not usable, source not fetched", slog.String("source", c.Name), logging.Err(err))
	return true
}
