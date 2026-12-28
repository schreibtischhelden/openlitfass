package settings

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
)

// conflictLog is what s.LogConflicts logs, in the text format.
func conflictLog(s Settings) string {
	var buf bytes.Buffer
	s.LogConflicts(logging.New(&buf, logging.FormatText, logging.LevelDebug))
	return buf.String()
}

// clearSettingsEnv makes sure the developer's own OL_ variables don't leak
// into a test.
func clearSettingsEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{EnvStaticPages, EnvSitemap, EnvEmbed, EnvFetchInterval, EnvFetchTimeout, EnvHTTPCache, EnvHTTPCacheMaxMB, EnvUserAgentContact, EnvAllowPrivate, EnvMaxEvents, EnvDaysAhead, EnvMaxConnections, EnvMaxConnectionsPerClient, EnvPublicHealthz, EnvMetrics, EnvDetailedStatus, EnvUpdateCheck, EnvHeaderTimeout, EnvBodyTimeout, EnvIdleTimeout, EnvStallTimeout, EnvCrowdedStallTimeout, EnvMinRateGrace, EnvMinRate, EnvMaxHeaderBytes, EnvLogClientIP, EnvShutdownDelay, EnvLogFormat, EnvLogLevel, EnvLanguage, EnvLanguages, EnvContentLanguage} {
		t.Setenv(key, "")
	}
}

// mustResolve resolves settings that must be valid.
func mustResolve(t *testing.T, c instance.Config, f Flags) Settings {
	t.Helper()
	s, err := Resolve(c, f)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return s
}

func ptr[T any](v T) *T { return &v }

func TestResolvePrecedence(t *testing.T) {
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvStaticPages, tt.env)
			cfg := instance.Config{StaticPages: tt.file}

			// Act
			got := mustResolve(t, cfg, Flags{StaticPages: tt.flag}).StaticPages

			// Assert
			if got.Value != tt.want || got.Source != tt.wantSource {
				t.Errorf("StaticPages = %t from %q, want %t from %q", got.Value, got.Source, tt.want, tt.wantSource)
			}
		})
	}
}

func TestResolveWarnsOnceWhenEnvironmentAndInstanceDiffer(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	t.Setenv(EnvSitemap, "false")
	t.Setenv(EnvHTTPCache, "true")
	cfg := instance.Config{Sitemap: ptr(true), HTTPCache: ptr(true)}

	// Act
	s := mustResolve(t, cfg, Flags{})

	// Assert
	if s.Sitemap.Value {
		t.Errorf("Sitemap = true, want false from %s", EnvSitemap)
	}
	out := conflictLog(s)
	want := `level=WARN msg="OL_ variable and instance.json differ" env=OL_SITEMAP_GENERATOR env_value=false key=sitemap file_value=true using=false from=OL_SITEMAP_GENERATOR`
	if strings.Count(out, "level=WARN") != 1 || !strings.Contains(out, want) {
		t.Errorf("log:\n%s\nwant exactly one warning: %s", out, want)
	}
}

func TestResolveFetchInterval(t *testing.T) {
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
		{"environment overrides instance.json", "0", ptr(30), 0, EnvFetchInterval},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvFetchInterval, tt.env)

			// Act
			got := mustResolve(t, instance.Config{FetchIntervalMinutes: tt.minutes}, Flags{}).FetchInterval

			// Assert
			if got.Value != tt.want || got.Source != tt.wantSource {
				t.Errorf("FetchInterval = %s from %q, want %s from %q", got.Value, got.Source, tt.want, tt.wantSource)
			}
		})
	}
}

func TestResolveFetchTimeout(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		minutes int
		want    time.Duration
	}{
		{"default", "", 0, instance.DefaultFetchTimeout},
		{"instance.json", "", 15, 15 * time.Minute},
		{"environment overrides instance.json", "90s", 15, 90 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvFetchTimeout, tt.env)

			// Act
			got := mustResolve(t, instance.Config{FetchTimeoutMinutes: tt.minutes}, Flags{}).Fetch().Timeout

			// Assert
			if got != tt.want {
				t.Errorf("Timeout = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestResolveUserAgentContact(t *testing.T) {
	tests := []struct {
		name       string
		env        string
		cfg        instance.Config
		want       string
		wantSource string
	}{
		{"nothing set", "", instance.Config{}, "", "default"},
		{"baseUrl", "", instance.Config{BaseURL: " https://musterstadt.test "}, "https://musterstadt.test", "instance.json baseUrl"},
		{"instance.json", "", instance.Config{BaseURL: "https://musterstadt.test", UserAgentContact: "mailto:a@musterstadt.test"}, "mailto:a@musterstadt.test", "instance.json userAgentContact"},
		{"environment overrides instance.json", "https://fork.example", instance.Config{UserAgentContact: "mailto:a@musterstadt.test"}, "https://fork.example", EnvUserAgentContact},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvUserAgentContact, tt.env)

			// Act
			got := mustResolve(t, tt.cfg, Flags{}).UserAgentContact

			// Assert
			if got.Value != tt.want || got.Source != tt.wantSource {
				t.Errorf("UserAgentContact = %q from %q, want %q from %q", got.Value, got.Source, tt.want, tt.wantSource)
			}
		})
	}
}

func TestResolveNamesOddUserAgentContacts(t *testing.T) {
	const fromFile = "instance.json userAgentContact"
	tests := []struct {
		name string
		env  string
		cfg  instance.Config
		want []string
	}{
		{"URL and mailto", "HTTPS://musterstadt.test/a?b=1", instance.Config{UserAgentContact: " mailto:a@musterstadt.test "}, nil},
		{"baseUrl is not looked at", "", instance.Config{BaseURL: "musterstadt.test"}, nil},
		{"browser token", "Mozilla/5.0 (X11)", instance.Config{}, []string{EnvUserAgentContact}},
		{"URL with a space", "", instance.Config{UserAgentContact: "https://musterstadt.test x"}, []string{fromFile}},
		{"no-break space", "", instance.Config{UserAgentContact: "https://musterstadt.test/\u00a0x"}, []string{fromFile}},
		{"brackets", "", instance.Config{UserAgentContact: "https://musterstadt.test/(x)"}, []string{fromFile}},
		{"both", "a@musterstadt.test", instance.Config{UserAgentContact: "javascript:alert"}, []string{EnvUserAgentContact, fromFile}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvUserAgentContact, tt.env)
			var buf bytes.Buffer

			// Act
			s := mustResolve(t, tt.cfg, Flags{})
			s.LogOddContacts(slog.New(slog.NewTextHandler(&buf, nil)))

			// Assert
			if !slices.Equal(s.OddContacts, tt.want) {
				t.Errorf("OddContacts = %q, want %q", s.OddContacts, tt.want)
			}
			if n := strings.Count(buf.String(), "level=WARN"); n != len(tt.want) {
				t.Errorf("log %q has %d warnings, want %d", buf.String(), n, len(tt.want))
			}
		})
	}
}

func TestResolveHTTPCache(t *testing.T) {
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvHTTPCache, tt.env)

			// Act
			got := mustResolve(t, instance.Config{HTTPCache: tt.file}, Flags{}).Fetch().HTTPCache

			// Assert
			if got != tt.want {
				t.Errorf("HTTPCache = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestResolveAllowPrivateAddresses(t *testing.T) {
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvAllowPrivate, tt.env)

			// Act
			got := mustResolve(t, instance.Config{AllowPrivateAddresses: tt.file}, Flags{}).Fetch().AllowPrivateAddresses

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
	t.Setenv(EnvFetchInterval, "1h")
	cfg := instance.Config{Sitemap: ptr(true), BaseURL: "https://musterstadt.test"}

	// Act
	got := mustResolve(t, cfg, Flags{StaticPages: ptr(true)}).String()

	// Assert
	for _, want := range []string{
		"static pages true (-static-pages)",
		"sitemap true (instance.json sitemap)",
		"fetch interval 1h0m0s (OL_FETCH_INTERVAL)",
		"fetch timeout 5m0s (default)",
		"http cache true (default)",
		`user-agent contact "https://musterstadt.test" (instance.json baseUrl)`,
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

func TestResolveMaxEventsPerSource(t *testing.T) {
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvMaxEvents, tt.env)

			// Act
			got := mustResolve(t, instance.Config{MaxEventsPerSource: tt.file}, Flags{}).Fetch().MaxEventsPerSource

			// Assert
			if got != tt.want {
				t.Errorf("MaxEventsPerSource = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestResolveDaysAhead(t *testing.T) {
	tests := []struct {
		name       string
		flag       *int
		env        string
		file       int
		want       int
		wantSource string
	}{
		{"default is no limit", nil, "", 0, 0, "default"},
		{"instance.json", nil, "", 180, 180, "instance.json daysAhead"},
		{"environment overrides instance.json", nil, "90", 180, 90, EnvDaysAhead},
		{"flag overrides the environment", ptr(30), "90", 180, 30, "-days-ahead"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvDaysAhead, tt.env)

			// Act
			got := mustResolve(t, instance.Config{DaysAhead: tt.file}, Flags{DaysAhead: tt.flag})

			// Assert
			if got.DaysAhead != (Setting[int]{Value: tt.want, Source: tt.wantSource}) || got.Fetch().DaysAhead != tt.want {
				t.Errorf("DaysAhead = %+v, want %d from %s", got.DaysAhead, tt.want, tt.wantSource)
			}
			if differs := tt.env != "" && tt.file != 0; differs != (len(got.Conflicts) == 1) {
				t.Errorf("conflicts = %v, want one: %t", got.Conflicts, differs)
			}
		})
	}
}

func TestResolveDefaultDuration(t *testing.T) {
	tests := []struct {
		name       string
		flag       *int
		env        string
		file       int
		want       int
		wantSource string
	}{
		{"default is none", nil, "", 0, 0, "default"},
		{"instance.json", nil, "", 120, 120, "instance.json defaultDuration"},
		{"environment overrides instance.json", nil, "90", 120, 90, EnvDefaultDuration},
		{"flag overrides the environment", ptr(30), "90", 120, 30, "-default-duration"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvDefaultDuration, tt.env)

			// Act
			got := mustResolve(t, instance.Config{DefaultDuration: tt.file}, Flags{DefaultDuration: tt.flag})

			// Assert
			if got.DefaultDuration != (Setting[int]{Value: tt.want, Source: tt.wantSource}) || got.Fetch().DefaultDuration != tt.want {
				t.Errorf("DefaultDuration = %+v, want %d from %s", got.DefaultDuration, tt.want, tt.wantSource)
			}
			if differs := tt.env != "" && tt.file != 0; differs != (len(got.Conflicts) == 1) {
				t.Errorf("conflicts = %v, want one: %t", got.Conflicts, differs)
			}
		})
	}
}

func TestResolveShowEstimatedEnd(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	t.Setenv(EnvShowEstimatedEnd, "true")

	// Act
	got := mustResolve(t, instance.Config{ShowEstimatedEnd: ptr(false)}, Flags{})

	// Assert
	if got.ShowEstimatedEnd != (Setting[bool]{Value: true, Source: EnvShowEstimatedEnd}) || !got.Fetch().ShowEstimatedEnd || len(got.Conflicts) != 1 {
		t.Errorf("ShowEstimatedEnd = %+v, conflicts %v", got.ShowEstimatedEnd, got.Conflicts)
	}
}

func TestResolveMaxConnections(t *testing.T) {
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvMaxConnections, tt.env)

			// Act
			got := mustResolve(t, instance.Config{MaxConnections: tt.file}, Flags{}).MaxConnections.Value

			// Assert
			if got != tt.want {
				t.Errorf("MaxConnections = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestResolveMaxConnectionsPerClient(t *testing.T) {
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvMaxConnectionsPerClient, tt.env)

			// Act
			got := mustResolve(t, instance.Config{MaxConnectionsPerClient: tt.file}, Flags{}).MaxConnectionsPerClient.Value

			// Assert
			if got != tt.want {
				t.Errorf("MaxConnectionsPerClient = %d, want %d", got, tt.want)
			}
		})
	}
}

//nolint:funlen // accepted: over the size or complexity limit, split when next changed
func TestResolveMonitoringEndpoints(t *testing.T) {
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
	}
	for _, ep := range endpoints {
		for _, tt := range tests {
			t.Run(ep.name+"/"+tt.name, func(t *testing.T) {
				// Arrange
				clearSettingsEnv(t)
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
				s := mustResolve(t, cfg, Flags{})
				got := ep.value(s)

				// Assert
				if got.Value != tt.want || got.Source != wantSource {
					t.Errorf("%s = %t (%s), want %t (%s)", ep.name, got.Value, got.Source, tt.want, wantSource)
				}
				if off := ep.off(s.Disabled()); off != !tt.want {
					t.Errorf("Disabled().%s = %t, want %t", ep.name, off, !tt.want)
				}
				if logs := conflictLog(s); strings.Contains(logs, "env="+ep.env) != tt.wantWarn {
					t.Errorf("warning logged = %t, want %t; log:\n%s", !tt.wantWarn, tt.wantWarn, logs)
				}
			})
		}
	}
}

func TestResolveHTTPCacheMaxMB(t *testing.T) {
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvHTTPCacheMaxMB, tt.env)

			// Act
			got := mustResolve(t, instance.Config{HTTPCacheMaxMB: tt.file}, Flags{}).Fetch().HTTPCacheMaxMB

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
		if got, _ := EnvBool("OL_TEST_BOOL", false); got != want {
			t.Errorf("EnvBool(%q) = %t, want %t", v, got, want)
		}
	}
}

func TestResolveEmbed(t *testing.T) {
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
			t.Setenv(EnvEmbed, tt.env)

			// Act
			got := mustResolve(t, instance.Config{Embed: tt.file}, Flags{Embed: tt.flag})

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

func TestResolveDurationRounding(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	t.Setenv(EnvDurationExtra, "10")

	// Act
	got := mustResolve(t, instance.Config{DurationStep: ptr(0), DurationExtra: ptr(5)}, Flags{})
	t.Setenv(EnvDurationExtra, "")
	byDefault := mustResolve(t, instance.Config{}, Flags{})

	// Assert
	if got.Fetch().DurationStep != 0 || got.Fetch().DurationExtra != 10 || len(got.Conflicts) != 1 {
		t.Errorf("step %+v, extra %+v, conflicts %v", got.DurationStep, got.DurationExtra, got.Conflicts)
	}
	if byDefault.Fetch().DurationStep != 15 || byDefault.Fetch().DurationExtra != 0 {
		t.Errorf("defaults: step %d, extra %d", byDefault.DurationStep.Value, byDefault.DurationExtra.Value)
	}
}
