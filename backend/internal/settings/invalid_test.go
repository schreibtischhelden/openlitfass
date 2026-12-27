package settings

import (
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
)

func TestResolveRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		env   map[string]string
		cfg   instance.Config
		flags Flags
		want  string
	}{
		{"bool in the environment", map[string]string{EnvStaticPages: "maybe"}, instance.Config{}, Flags{}, `OL_STATIC_PAGES: invalid value "maybe" (want true or false)`},
		{"update check", map[string]string{EnvUpdateCheck: "nope"}, instance.Config{}, Flags{}, `OL_UPDATE_CHECK: invalid value "nope"`},
		{"int in the environment", map[string]string{EnvMaxConnections: "-5"}, instance.Config{}, Flags{}, `OL_MAX_CONNECTIONS: invalid value "-5" (want a whole number from 1 to 1000000)`},
		{"int not a number", map[string]string{EnvMaxEvents: "many"}, instance.Config{}, Flags{}, `OL_MAX_EVENTS_PER_SOURCE: invalid value "many"`},
		{"int zero where one is the minimum", map[string]string{EnvHTTPCacheMaxMB: "0"}, instance.Config{}, Flags{}, `OL_HTTP_CACHE_MAX_MB: invalid value "0"`},
		{"int above the upper bound", map[string]string{EnvHTTPCacheMaxMB: "99999999999"}, instance.Config{}, Flags{}, `OL_HTTP_CACHE_MAX_MB: invalid value "99999999999"`},
		{"int below zero", map[string]string{EnvMaxConnectionsPerClient: "-1"}, instance.Config{}, Flags{}, `OL_MAX_CONNECTIONS_PER_CLIENT: invalid value "-1"`},
		{"duration in the environment", map[string]string{EnvFetchInterval: "soon"}, instance.Config{}, Flags{}, `OL_FETCH_INTERVAL: invalid value "soon"`},
		{"duration below the minimum", map[string]string{EnvFetchTimeout: "0"}, instance.Config{}, Flags{}, `OL_FETCH_TIMEOUT: invalid value "0"`},
		{"duration above the upper bound", map[string]string{EnvFetchInterval: "999999h"}, instance.Config{}, Flags{}, `OL_FETCH_INTERVAL: invalid value "999999h"`},
		{"blank text", map[string]string{EnvUserAgentContact: "  "}, instance.Config{}, Flags{}, `OL_USER_AGENT_CONTACT: invalid value "  "`},
		{"flag", nil, instance.Config{}, Flags{FetchInterval: ptr(-time.Hour)}, `-interval: invalid value "-1h0m0s"`},
		{"file negative interval", nil, instance.Config{FetchIntervalMinutes: ptr(-5)}, Flags{}, `instance.json fetchIntervalMinutes: invalid value "-5"`},
		{"file huge interval", nil, instance.Config{FetchIntervalMinutes: ptr(1 << 40)}, Flags{}, `instance.json fetchIntervalMinutes: invalid value "1099511627776"`},
		{"file negative timeout", nil, instance.Config{FetchTimeoutMinutes: -1}, Flags{}, `instance.json fetchTimeoutMinutes: invalid value "-1"`},
		{"days ahead not a number", map[string]string{EnvDaysAhead: "soon"}, instance.Config{}, Flags{}, `OL_DAYS_AHEAD: invalid value "soon"`},
		{"file negative days ahead", nil, instance.Config{DaysAhead: -1}, Flags{}, `instance.json daysAhead: invalid value "-1"`},
		{"flag zero days ahead", nil, instance.Config{}, Flags{DaysAhead: ptr(0)}, `-days-ahead: invalid value "0"`},
		{"file negative events", nil, instance.Config{MaxEventsPerSource: -1}, Flags{}, `instance.json maxEventsPerSource: invalid value "-1"`},
		{"file huge cache", nil, instance.Config{HTTPCacheMaxMB: 1 << 40}, Flags{}, `instance.json httpCacheMaxMB: invalid value "1099511627776"`},
		{"file negative connections", nil, instance.Config{MaxConnections: -5}, Flags{}, `instance.json maxConnections: invalid value "-5"`},
		{"file negative per client", nil, instance.Config{MaxConnectionsPerClient: ptr(-1)}, Flags{}, `instance.json maxConnectionsPerClient: invalid value "-1"`},
		{"invalid layer shadowed by a valid flag still fails", map[string]string{EnvFetchInterval: "soon"}, instance.Config{}, Flags{FetchInterval: ptr(time.Hour)}, `OL_FETCH_INTERVAL: invalid value "soon"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			// Act
			_, err := Resolve(tt.cfg, tt.flags)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestResolveReportsAllInvalidValuesAtOnce(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	t.Setenv(EnvMaxConnections, "-5")
	t.Setenv(EnvEmbed, "maybe")
	cfg := instance.Config{HTTPCacheMaxMB: -1}

	// Act
	_, err := Resolve(cfg, Flags{FetchInterval: ptr(-time.Second)})

	// Assert
	if err == nil {
		t.Fatal("error = nil, want one")
	}
	for _, want := range []string{"OL_MAX_CONNECTIONS", "OL_EMBED", "instance.json httpCacheMaxMB", "-interval"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
	if n := strings.Count(err.Error(), "\n") + 1; n != 4 {
		t.Errorf("error has %d lines, want 4:\n%v", n, err)
	}
}

func TestResolveAcceptsUpperBounds(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	cfg := instance.Config{HTTPCacheMaxMB: maxHTTPCacheMaxMB, MaxConnections: maxConnectionsCap, FetchIntervalMinutes: ptr(maxIntervalMinutes)}

	// Act
	s, err := Resolve(cfg, Flags{})

	// Assert
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if s.HTTPCacheMaxMB.Value != maxHTTPCacheMaxMB || s.FetchInterval.Value != maxDurationSetting {
		t.Errorf("got cache %d MiB, interval %s", s.HTTPCacheMaxMB.Value, s.FetchInterval.Value)
	}
}
