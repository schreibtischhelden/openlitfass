package settings

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

// Upper bounds: far above any sensible value, low enough that converting a
// setting (MiB to bytes, minutes to a duration) cannot overflow.
const (
	maxHTTPCacheMaxMB     = 1 << 20 // 1 TiB
	maxEventsPerSourceCap = 1_000_000
	maxConnectionsCap     = 1_000_000
	maxIntervalMinutes    = 365 * 24 * 60
	maxDurationSetting    = time.Duration(maxIntervalMinutes) * time.Minute
)

func parseBool(s string) (bool, error) {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, errors.New("want true or false")
	}
	return b, nil
}

// wantInt describes a whole number from minimum to maximum.
func wantInt(minimum, maximum int) string {
	return fmt.Sprintf("want a whole number from %d to %d", minimum, maximum)
}

// intParser parses a whole number from minimum to maximum.
func intParser(minimum, maximum int) func(string) (int, error) {
	return func(s string) (int, error) {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || n < minimum || n > maximum {
			return 0, errors.New(wantInt(minimum, maximum))
		}
		return n, nil
	}
}

// wantDuration describes a duration from minimum to maximum.
func wantDuration(minimum, maximum time.Duration) string {
	return fmt.Sprintf("want %s from %s to %s", "a duration such as 6h or 30m", minimum, maximum)
}

// durationParser parses Go durations ("6h", "30m", "0") from minimum to
// maximum.
func durationParser(minimum, maximum time.Duration) func(string) (time.Duration, error) {
	return func(s string) (time.Duration, error) {
		d, err := time.ParseDuration(s)
		if err != nil || d < minimum || d > maximum {
			return 0, errors.New(wantDuration(minimum, maximum))
		}
		return d, nil
	}
}

func parseText(s string) (string, error) {
	if s = strings.TrimSpace(s); s == "" {
		return "", errors.New("want a non-blank text")
	}
	return s, nil
}

// EnvOr returns $key, or def if unset or empty.
func EnvOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// EnvBool parses $key as a boolean (true/false, 1/0, …); unset or empty
// gives def. An invalid value also gives def, with a log line: callers
// that may stop on it use ResolveSettings, which reports it as an error.
func EnvBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := parseBool(v)
	if err != nil {
		log.Printf("ignoring invalid %s=%q (%v)", key, v, err) //nolint:gosec // %q escapes control characters
		return def
	}
	return b
}
