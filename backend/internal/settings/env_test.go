package settings

import (
	"bytes"
	"log"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
)

// captureLog collects what the standard logger writes during the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

// clearSettingsEnv makes sure the developer's own OL_ variables don't leak
// into a test.
func clearSettingsEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{EnvStaticPages, EnvSitemap, EnvEmbed, EnvFetchInterval, EnvFetchTimeout, EnvHTTPCache, EnvHTTPCacheMaxMB, EnvUserAgentContact, EnvAllowPrivate, EnvMaxEvents, EnvMaxConnections, EnvMaxConnectionsPerClient, EnvPublicHealthz, EnvMetrics, EnvDetailedStatus} {
		t.Setenv(key, "")
	}
}

func ptr[T any](v T) *T { return &v }

func TestResolveSettingsPrecedence(t *testing.T) {
	tests := []struct {
		name       string
		flag       *bool
		env        string
		file       *bool
		want       bool
		wantSource string
	}{
		{"default", nil, "", nil, false, "default"},
		{"instance.json", nil, "", ptr(true), true, "instance.json staticPages"},
		{"environment", nil, "true", nil, true, EnvStaticPages},
		{"environment overrides instance.json", nil, "false", ptr(true), false, EnvStaticPages},
		{"flag overrides environment and instance.json", ptr(true), "false", ptr(false), true, "-static-pages"},
		{"invalid environment falls through to instance.json", nil, "maybe", ptr(true), true, "instance.json staticPages"},
		{"invalid environment falls through to the default", nil, "maybe", nil, false, "default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvStaticPages, tt.env)
			cfg := instance.Config{StaticPages: tt.file}

			// Act
			got := ResolveSettings(cfg, Flags{StaticPages: tt.flag}).StaticPages

			// Assert
			if got.Value != tt.want || got.Source != tt.wantSource {
				t.Errorf("StaticPages = %t from %q, want %t from %q", got.Value, got.Source, tt.want, tt.wantSource)
			}
		})
	}
}

func TestResolveSettingsWarnsOnceWhenEnvironmentAndInstanceDiffer(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	logs := captureLog(t)
	t.Setenv(EnvSitemap, "false")
	t.Setenv(EnvHTTPCache, "true")
	cfg := instance.Config{Sitemap: ptr(true), HTTPCache: ptr(true)}

	// Act
	s := ResolveSettings(cfg, Flags{})

	// Assert
	if s.Sitemap.Value {
		t.Errorf("Sitemap = true, want false from %s", EnvSitemap)
	}
	out := logs.String()
	want := "warning: OL_SITEMAP_GENERATOR=false and instance.json sitemap=true differ; using false (OL_SITEMAP_GENERATOR)"
	if strings.Count(out, "warning:") != 1 || !strings.Contains(out, want) {
		t.Errorf("log:\n%s\nwant exactly one warning: %s", out, want)
	}
}

func TestResolveSettingsLogsInvalidEnvironment(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	logs := captureLog(t)
	t.Setenv(EnvFetchTimeout, "0")

	// Act
	s := ResolveSettings(instance.Config{FetchTimeoutMinutes: 15}, Flags{})

	// Assert
	if s.FetchTimeout.Value != 15*time.Minute || s.FetchTimeout.Source != "instance.json fetchTimeoutMinutes" {
		t.Errorf("FetchTimeout = %s from %q, want 15m from instance.json", s.FetchTimeout.Value, s.FetchTimeout.Source)
	}
	if !strings.Contains(logs.String(), `ignoring invalid OL_FETCH_TIMEOUT="0"`) {
		t.Errorf("log:\n%s\nwant a line about the invalid OL_FETCH_TIMEOUT", logs)
	}
}

func TestResolveSettingsFetchInterval(t *testing.T) {
	tests := []struct {
		name       string
		env        string
		minutes    *int
		want       time.Duration
		wantSource string
	}{
		{"default", "", nil, 6 * time.Hour, "default"},
		{"instance.json", "", ptr(90), 90 * time.Minute, "instance.json fetchIntervalMinutes"},
		{"instance.json 0 only serves", "", ptr(0), 0, "instance.json fetchIntervalMinutes"},
		{"negative instance.json is ignored", "", ptr(-5), 6 * time.Hour, "default"},
		{"environment overrides instance.json", "0", ptr(30), 0, EnvFetchInterval},
		{"invalid environment falls through", "soon", ptr(30), 30 * time.Minute, "instance.json fetchIntervalMinutes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvFetchInterval, tt.env)

			// Act
			got := ResolveSettings(instance.Config{FetchIntervalMinutes: tt.minutes}, Flags{}).FetchInterval

			// Assert
			if got.Value != tt.want || got.Source != tt.wantSource {
				t.Errorf("FetchInterval = %s from %q, want %s from %q", got.Value, got.Source, tt.want, tt.wantSource)
			}
		})
	}
}

func TestResolveSettingsFetchTimeout(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		minutes int
		want    time.Duration
	}{
		{"default", "", 0, instance.DefaultFetchTimeout},
		{"negative instance.json is the default", "", -1, instance.DefaultFetchTimeout},
		{"instance.json", "", 15, 15 * time.Minute},
		{"environment overrides instance.json", "90s", 15, 90 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvFetchTimeout, tt.env)

			// Act
			got := ResolveSettings(instance.Config{FetchTimeoutMinutes: tt.minutes}, Flags{}).Fetch().Timeout

			// Assert
			if got != tt.want {
				t.Errorf("Timeout = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestResolveSettingsUserAgentContact(t *testing.T) {
	tests := []struct {
		name       string
		env        string
		cfg        instance.Config
		want       string
		wantSource string
	}{
		{"nothing set", "", instance.Config{}, "", "default"},
		{"baseUrl", "", instance.Config{BaseURL: " https://example.org "}, "https://example.org", "instance.json baseUrl"},
		{"instance.json", "", instance.Config{BaseURL: "https://example.org", UserAgentContact: "mailto:a@example.org"}, "mailto:a@example.org", "instance.json userAgentContact"},
		{"environment overrides instance.json", "https://fork.example", instance.Config{UserAgentContact: "mailto:a@example.org"}, "https://fork.example", EnvUserAgentContact},
		{"blank environment is not set", "  ", instance.Config{BaseURL: "https://example.org"}, "https://example.org", "instance.json baseUrl"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvUserAgentContact, tt.env)

			// Act
			got := ResolveSettings(tt.cfg, Flags{}).UserAgentContact

			// Assert
			if got.Value != tt.want || got.Source != tt.wantSource {
				t.Errorf("UserAgentContact = %q from %q, want %q from %q", got.Value, got.Source, tt.want, tt.wantSource)
			}
		})
	}
}

func TestResolveSettingsHTTPCache(t *testing.T) {
	tests := []struct {
		name string
		env  string
		file *bool
		want bool
	}{
		{"default", "", nil, true},
		{"instance.json off", "", ptr(false), false},
		{"environment off", "false", nil, false},
		{"environment overrides instance.json", "false", ptr(true), false},
		{"environment on overrides instance.json off", "true", ptr(false), true},
		{"invalid environment falls back to instance.json", "maybe", ptr(false), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvHTTPCache, tt.env)

			// Act
			got := ResolveSettings(instance.Config{HTTPCache: tt.file}, Flags{}).Fetch().HTTPCache

			// Assert
			if got != tt.want {
				t.Errorf("HTTPCache = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestResolveSettingsAllowPrivateAddresses(t *testing.T) {
	tests := []struct {
		name string
		env  string
		file *bool
		want bool
	}{
		{"default", "", nil, false},
		{"instance.json on", "", ptr(true), true},
		{"environment on", "true", nil, true},
		{"environment off overrides instance.json on", "false", ptr(true), false},
		{"environment on overrides instance.json off", "true", ptr(false), true},
		{"invalid environment falls back to the default", "maybe", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvAllowPrivate, tt.env)

			// Act
			got := ResolveSettings(instance.Config{AllowPrivateAddresses: tt.file}, Flags{}).Fetch().AllowPrivateAddresses

			// Assert
			if got != tt.want {
				t.Errorf("AllowPrivateAddresses = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestSettingsStringNamesEverySource(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	captureLog(t)
	t.Setenv(EnvFetchInterval, "1h")
	cfg := instance.Config{Sitemap: ptr(true), BaseURL: "https://example.org"}

	// Act
	got := ResolveSettings(cfg, Flags{StaticPages: ptr(true)}).String()

	// Assert
	for _, want := range []string{
		"static pages true (-static-pages)",
		"sitemap true (instance.json sitemap)",
		"fetch interval 1h0m0s (OL_FETCH_INTERVAL)",
		"fetch timeout 5m0s (default)",
		"http cache true (default)",
		`user-agent contact "https://example.org" (instance.json baseUrl)`,
		"private addresses false (default)",
		"events per source 5000 (default)",
		"connections 256 (default)",
		"public healthz true (default)",
		"metrics true (default)",
		"detailed status true (default)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("String() = %s\nmissing %q", got, want)
		}
	}
}

func TestResolveSettingsMaxEventsPerSource(t *testing.T) {
	tests := []struct {
		name string
		env  string
		file int
		want int
	}{
		{"default", "", 0, 5000},
		{"instance.json", "", 800, 800},
		{"environment", "20000", 0, 20000},
		{"environment overrides instance.json", "300", 800, 300},
		{"invalid environment falls back to instance.json", "many", 800, 800},
		{"zero in the environment is invalid", "0", 0, 5000},
		{"negative value in instance.json is ignored", "", -1, 5000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvMaxEvents, tt.env)

			// Act
			got := ResolveSettings(instance.Config{MaxEventsPerSource: tt.file}, Flags{}).Fetch().MaxEventsPerSource

			// Assert
			if got != tt.want {
				t.Errorf("MaxEventsPerSource = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestResolveSettingsMaxConnections(t *testing.T) {
	tests := []struct {
		name string
		env  string
		file int
		want int
	}{
		{"default", "", 0, 256},
		{"instance.json", "", 100, 100},
		{"environment", "1000", 0, 1000},
		{"environment overrides instance.json", "50", 100, 50},
		{"invalid environment falls back to instance.json", "lots", 100, 100},
		{"zero in the environment is invalid", "0", 0, 256},
		{"negative value in instance.json is ignored", "", -5, 256},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvMaxConnections, tt.env)

			// Act
			got := ResolveSettings(instance.Config{MaxConnections: tt.file}, Flags{}).MaxConnections.Value

			// Assert
			if got != tt.want {
				t.Errorf("MaxConnections = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestResolveSettingsMaxConnectionsPerClient(t *testing.T) {
	intp := func(n int) *int { return &n }
	tests := []struct {
		name string
		env  string
		file *int
		want int
	}{
		{"default", "", nil, 16},
		{"instance.json", "", intp(4), 4},
		{"zero in instance.json switches the limit off", "", intp(0), 0},
		{"environment overrides instance.json", "32", intp(4), 32},
		{"zero in the environment switches the limit off", "0", intp(4), 0},
		{"invalid environment falls back to instance.json", "many", intp(4), 4},
		{"negative value in instance.json is ignored", "", intp(-1), 16},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvMaxConnectionsPerClient, tt.env)

			// Act
			got := ResolveSettings(instance.Config{MaxConnectionsPerClient: tt.file}, Flags{}).MaxConnectionsPerClient.Value

			// Assert
			if got != tt.want {
				t.Errorf("MaxConnectionsPerClient = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestResolveSettingsMonitoringEndpoints(t *testing.T) {
	type endpoint struct {
		name  string
		env   string
		set   func(*instance.Config, *bool)
		value func(Settings) Setting[bool]
		off   func(Endpoints) bool
	}
	endpoints := []endpoint{
		{"publicHealthz", EnvPublicHealthz,
			func(c *instance.Config, b *bool) { c.PublicHealthz = b },
			func(s Settings) Setting[bool] { return s.PublicHealthz },
			func(e Endpoints) bool { return e.PublicHealthz }},
		{"metrics", EnvMetrics,
			func(c *instance.Config, b *bool) { c.Metrics = b },
			func(s Settings) Setting[bool] { return s.Metrics },
			func(e Endpoints) bool { return e.Metrics }},
		{"detailedStatus", EnvDetailedStatus,
			func(c *instance.Config, b *bool) { c.DetailedStatus = b },
			func(s Settings) Setting[bool] { return s.DetailedStatus },
			func(e Endpoints) bool { return e.DetailedStatus }},
	}
	tests := []struct {
		name       string
		env        string
		file       *bool
		want       bool
		wantSource string
		wantWarn   bool
	}{
		{"default on", "", nil, true, "default", false},
		{"instance.json off", "", ptr(false), false, "instance.json ", false},
		{"environment off", "false", nil, false, "env", false},
		{"environment on overrides instance.json off", "true", ptr(false), true, "env", true},
		{"environment off overrides instance.json on", "false", ptr(true), false, "env", true},
		{"invalid environment falls back to instance.json", "maybe", ptr(false), false, "instance.json ", false},
	}
	for _, ep := range endpoints {
		for _, tt := range tests {
			t.Run(ep.name+"/"+tt.name, func(t *testing.T) {
				// Arrange
				clearSettingsEnv(t)
				logs := captureLog(t)
				t.Setenv(ep.env, tt.env)
				var cfg instance.Config
				ep.set(&cfg, tt.file)
				wantSource := tt.wantSource
				switch wantSource {
				case "env":
					wantSource = ep.env
				case "instance.json ":
					wantSource += ep.name
				}

				// Act
				s := ResolveSettings(cfg, Flags{})
				got := ep.value(s)

				// Assert
				if got.Value != tt.want || got.Source != wantSource {
					t.Errorf("%s = %t (%s), want %t (%s)", ep.name, got.Value, got.Source, tt.want, wantSource)
				}
				if off := ep.off(s.Disabled()); off != !tt.want {
					t.Errorf("Disabled().%s = %t, want %t", ep.name, off, !tt.want)
				}
				if warned := strings.Contains(logs.String(), "warning: "+ep.env); warned != tt.wantWarn {
					t.Errorf("warning logged = %t, want %t; log:\n%s", warned, tt.wantWarn, logs)
				}
			})
		}
	}
}

func TestResolveSettingsHTTPCacheMaxMB(t *testing.T) {
	tests := []struct {
		name string
		env  string
		file int
		want int
	}{
		{"default", "", 0, 256},
		{"instance.json", "", 64, 64},
		{"environment", "1024", 0, 1024},
		{"environment overrides instance.json", "32", 64, 32},
		{"invalid environment falls back to instance.json", "much", 64, 64},
		{"zero in the environment is invalid", "0", 0, 256},
		{"negative value in instance.json is ignored", "", -1, 256},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvHTTPCacheMaxMB, tt.env)

			// Act
			got := ResolveSettings(instance.Config{HTTPCacheMaxMB: tt.file}, Flags{}).Fetch().HTTPCacheMaxMB

			// Assert
			if got != tt.want {
				t.Errorf("HTTPCacheMaxMB = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestEnvBool(t *testing.T) {
	for v, want := range map[string]bool{"": false, "true": true, "1": true, "false": false, "ja": false} {
		t.Setenv("OL_TEST_BOOL", v)
		if got := EnvBool("OL_TEST_BOOL", false); got != want {
			t.Errorf("EnvBool(%q) = %t, want %t", v, got, want)
		}
	}
}

func TestResolveSettingsEmbed(t *testing.T) {
	tests := []struct {
		name       string
		flag       *bool
		env        string
		file       *bool
		want       bool
		wantSource string
	}{
		{"default", nil, "", nil, false, "default"},
		{"instance.json", nil, "", ptr(true), true, "instance.json embed"},
		{"environment overrides instance.json", nil, "false", ptr(true), false, EnvEmbed},
		{"flag overrides environment", ptr(true), "false", nil, true, "-embed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvEmbed, tt.env)

			// Act
			got := ResolveSettings(instance.Config{Embed: tt.file}, Flags{Embed: tt.flag})

			// Assert
			if got.Embed.Value != tt.want || got.Embed.Source != tt.wantSource {
				t.Errorf("Embed = %t from %q, want %t from %q", got.Embed.Value, got.Embed.Source, tt.want, tt.wantSource)
			}
			if got.SiteOptions().Embed != tt.want {
				t.Errorf("SiteOptions().Embed = %t, want %t", got.SiteOptions().Embed, tt.want)
			}
		})
	}
}
