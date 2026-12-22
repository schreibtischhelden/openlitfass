// Package update checks whether a newer openLitfass release exists and
// logs it.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
)

// Update check: serve asks GitHub once a day for the latest openLitfass
// release and logs a warning when it is newer than the running version.
// Only the log: a hint on the public site would tell everyone which
// instances are outdated. Development builds (no release version) and
// OL_UPDATE_CHECK=false skip it; a failed check changes nothing but a log
// line and is tried again the next day.
const (
	latestReleaseURL    = "https://api.github.com/repos/schreibtischhelden/openlitfass/releases/latest"
	releaseTagURL       = "https://github.com/schreibtischhelden/openlitfass/releases/tag/"
	updateCheckDelay    = time.Minute // after start, so the first fetch goes first
	updateCheckInterval = 24 * time.Hour
	updateCheckTimeout  = 30 * time.Second
	maxReleaseResponse  = 1 << 20
)

// Enabled reports whether this build checks for updates: a
// release version and OL_UPDATE_CHECK not false. It logs why not to l.
func Enabled(l *slog.Logger) bool {
	l = logging.OrDiscard(l)
	if _, ok := parseVersion(settings.Version); !ok {
		l.Info("update check skipped: development build", slog.String("version", settings.Version))
		return false
	}
	on, err := settings.EnvBool(settings.EnvUpdateCheck, true)
	if err != nil {
		l.Warn("invalid setting ignored", logging.Err(err))
	}
	if !on {
		l.Info("update check off", slog.String("env", settings.EnvUpdateCheck))
		return false
	}
	return true
}

// Check runs one update check if Enabled, for one-shot commands such as
// fetch. Failures are only logged, to l.
func Check(ctx context.Context, l *slog.Logger) {
	if Enabled(l) {
		newUpdateChecker(l).run(ctx)
	}
}

// updateChecker asks latestURL for the newest release and compares it
// with version.
type updateChecker struct {
	client    *http.Client
	latestURL string
	version   string
	log       *slog.Logger
}

// newUpdateChecker uses its own client rather than the sources' one:
// robots.txt, throttling and the HTTP cache are for event sources, and the
// project needs no instance URL in the User-Agent.
func newUpdateChecker(l *slog.Logger) *updateChecker {
	return &updateChecker{
		client:    &http.Client{Timeout: updateCheckTimeout},
		latestURL: latestReleaseURL,
		version:   settings.Version,
		log:       logging.OrDiscard(l),
	}
}

// Run checks a minute after the start and then once a day until ctx is
// done, for serve, logging to l. The caller asks Enabled first.
func Run(ctx context.Context, l *slog.Logger) {
	runUpdateChecks(ctx, newUpdateChecker(l), updateCheckDelay, updateCheckInterval)
}

// runUpdateChecks checks after delay and then every interval until ctx
// is done.
func runUpdateChecks(ctx context.Context, c *updateChecker, delay, interval time.Duration) {
	wait := delay
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		c.run(ctx)
		wait = interval
	}
}

// run is one check whose failure, even a panic, ends in a log line.
func (c *updateChecker) run(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			c.log.Error("update check panicked", slog.Any("panic", r), slog.String("stack", string(debug.Stack())))
		}
	}()
	if err := c.check(ctx); err != nil && ctx.Err() == nil {
		c.log.Warn("update check failed", logging.Err(err))
	}
}

// check logs a warning when the latest release is newer than c.version.
func (c *updateChecker) check(ctx context.Context) error {
	running, ok := parseVersion(c.version)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, updateCheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.latestURL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("User-Agent", httpfetch.ProjectUserAgent(c.version))
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("request latest release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("latest release: HTTP %d", resp.StatusCode)
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseResponse)).Decode(&rel); err != nil {
		return fmt.Errorf("latest release: %w", err)
	}
	latest, ok := parseVersion(rel.TagName)
	if !ok {
		return errors.New("latest release has no version tag")
	}
	if running.less(latest) {
		c.log.Warn("newer openLitfass release available",
			slog.String("latest", latest.String()), slog.String("running", running.String()),
			slog.String("url", releaseTagURL+"v"+latest.String()))
	}
	return nil
}

// version is a release version: major.minor.patch with an optional
// pre-release ("0.10.0", "v1.2.3-rc.1"). Build metadata is ignored.
type version struct {
	major, minor, patch int
	pre                 string
}

// parseVersion accepts "1.2.3" with optional "v" prefix, pre-release and
// build metadata. Anything else ("dev", "main", "sha-…") is no release.
func parseVersion(s string) (version, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s, _, _ = strings.Cut(s, "+")
	s, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return version{}, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || p == "" || (len(p) > 1 && p[0] == '0') {
			return version{}, false
		}
		n[i] = v
	}
	for _, r := range pre {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '.' && r != '-' {
			return version{}, false
		}
	}
	return version{major: n[0], minor: n[1], patch: n[2], pre: pre}, true
}

func (v version) String() string {
	s := strconv.Itoa(v.major) + "." + strconv.Itoa(v.minor) + "." + strconv.Itoa(v.patch)
	if v.pre != "" {
		s += "-" + v.pre
	}
	return s
}

// less: numbers first; a pre-release comes before its release, and
// pre-releases compare as text (enough for rc.1 < rc.2).
func (v version) less(o version) bool {
	if v.major != o.major {
		return v.major < o.major
	}
	if v.minor != o.minor {
		return v.minor < o.minor
	}
	if v.patch != o.patch {
		return v.patch < o.patch
	}
	switch {
	case v.pre == o.pre:
		return false
	case v.pre == "":
		return false
	case o.pre == "":
		return true
	default:
		return v.pre < o.pre
	}
}
