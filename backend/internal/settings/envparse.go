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

func parseBool(s string) (bool, error) {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, errors.New("expected true or false")
	}
	return b, nil
}

func parsePositiveInt(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 {
		return 0, errors.New("expected a whole number of at least 1")
	}
	return n, nil
}

func parseNonNegativeInt(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0, errors.New("expected a whole number of at least 0")
	}
	return n, nil
}

// durationParser parses Go durations ("6h", "30m", "0") of at least
// minimum.
func durationParser(minimum time.Duration) func(string) (time.Duration, error) {
	return func(s string) (time.Duration, error) {
		d, err := time.ParseDuration(s)
		if err != nil {
			return 0, errors.New("expected a duration such as 6h or 30m")
		}
		if d < minimum {
			return 0, fmt.Errorf("expected at least %s", minimum)
		}
		return d, nil
	}
}

func parseText(s string) (string, error) {
	if s = strings.TrimSpace(s); s == "" {
		return "", errors.New("blank")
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

// EnvBool parses $key as a boolean (true/false, 1/0, …); unset, empty or
// invalid values give def (invalid ones with a log line).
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
