package app

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/sources"
)

// Environment variables: all start with OL_ (openLitfass), so they don't
// clash with others in a container or CI job. Optional features are off
// by default - not every instance wants SEO extras.
const (
	EnvInstanceDir             = "OL_INSTANCE_DIR"               // instance directory (default: argument, else .)
	EnvWebDir                  = "OL_WEB_DIR"                    // core frontend directory
	EnvListenAddr              = "OL_LISTEN_ADDR"                // serve: HTTP listen address
	EnvMetricsAddr             = "OL_METRICS_ADDR"               // serve: listen address for /metrics and the detailed /healthz; unset = off
	EnvHealthAddr              = "OL_HEALTH_ADDR"                // serve: listen address for a /healthz outside the connection cap; unset = off
	EnvFetchInterval           = "OL_FETCH_INTERVAL"             // serve: fetch interval, 0 = only serve; instance.json fetchIntervalMinutes
	EnvFetchTimeout            = "OL_FETCH_TIMEOUT"              // fetch: time limit of a run; instance.json fetchTimeoutMinutes
	EnvPublicDir               = "OL_PUBLIC_DIR"                 // serve: build directory
	EnvStaticPages             = "OL_STATIC_PAGES"               // static event pages + pre-rendered start page; instance.json staticPages
	EnvSitemap                 = "OL_SITEMAP_GENERATOR"          // sitemap.xml + robots.txt; instance.json sitemap
	EnvEmbed                   = "OL_EMBED"                      // embed.html for iframes on other websites; instance.json embed
	EnvHTTPCache               = "OL_HTTP_CACHE"                 // fetch: HTTP cache on/off; instance.json httpCache
	EnvHTTPCacheMaxMB          = "OL_HTTP_CACHE_MAX_MB"          // fetch: size limit of the HTTP cache in MiB; instance.json httpCacheMaxMB
	EnvUserAgentContact        = "OL_USER_AGENT_CONTACT"         // fetch: contact in the User-Agent; instance.json userAgentContact
	EnvAllowPrivate            = "OL_ALLOW_PRIVATE_ADDRESSES"    // fetch: sources may reach loopback/private addresses; instance.json allowPrivateAddresses
	EnvMaxEvents               = "OL_MAX_EVENTS_PER_SOURCE"      // fetch: events one source may contribute to a run; instance.json maxEventsPerSource
	EnvMaxConnections          = "OL_MAX_CONNECTIONS"            // serve: open connections of the site's listener; instance.json maxConnections
	EnvMaxConnectionsPerClient = "OL_MAX_CONNECTIONS_PER_CLIENT" // serve: connections of one public address while crowded, 0 = no limit; instance.json maxConnectionsPerClient
	EnvUpdateCheck             = "OL_UPDATE_CHECK"               // serve, fetch: daily update check (log only), default true
	EnvPublicHealthz           = "OL_PUBLIC_HEALTHZ"             // serve: /healthz on the site's port; instance.json publicHealthz
	EnvMetrics                 = "OL_METRICS"                    // serve: /metrics on the metrics listener; instance.json metrics
	EnvDetailedStatus          = "OL_DETAILED_STATUS"            // serve: detailed /healthz on the metrics listener; instance.json detailedStatus
	defaultWebDir              = "/opt/openlitfass/web"
	defaultFetchPeriod         = 6 * time.Hour
)

// SiteOptions switches optional parts of the built site on.
type SiteOptions struct {
	// StaticPages renders termine/ (a page per event, list of all events)
	// and pre-renders today's events into index.html - for search engines,
	// link previews and visitors without JavaScript. Shared links then point
	// to the event's static page.
	StaticPages bool
	// Sitemap writes sitemap.xml and robots.txt (needs baseUrl).
	Sitemap bool
	// Embed writes embed.html, the event list for iframes on other
	// websites (see embed.go).
	Embed bool
}

// Setting is the effective value of a setting and where it comes from:
// "-flag", an OL_ variable, "instance.json <field>" or "default".
type Setting[T comparable] struct {
	Value  T
	Source string
}

// Settings are the values that can come from a command-line flag, an OL_
// variable and instance.json. They are resolved once at start-up
// (ResolveSettings), in this order: flag, OL_ variable, instance.json,
// default. The environment wins over instance.json so one Compose file can
// align several instances.
type Settings struct {
	StaticPages             Setting[bool]
	Sitemap                 Setting[bool]
	Embed                   Setting[bool]
	FetchInterval           Setting[time.Duration]
	FetchTimeout            Setting[time.Duration]
	HTTPCache               Setting[bool]
	HTTPCacheMaxMB          Setting[int]
	UserAgentContact        Setting[string]
	AllowPrivate            Setting[bool]
	MaxEvents               Setting[int]
	MaxConnections          Setting[int]
	MaxConnectionsPerClient Setting[int]
	PublicHealthz           Setting[bool]
	Metrics                 Setting[bool]
	DetailedStatus          Setting[bool]
}

// Endpoints names the monitoring endpoints serve leaves out. The zero
// value serves all of them, so a Server built without settings behaves as
// before the switches existed.
type Endpoints struct {
	// PublicHealthz leaves /healthz off the site's port; the listener of
	// HealthAddr still serves it.
	PublicHealthz bool
	// Metrics leaves /metrics off the metrics listener.
	Metrics bool
	// DetailedStatus leaves the detailed /healthz off the metrics listener.
	DetailedStatus bool
}

// Flags are the command-line values of settings; nil when the flag was not
// given.
type Flags struct {
	StaticPages   *bool
	Sitemap       *bool
	Embed         *bool
	FetchInterval *time.Duration
}

// FetchSettings are the settings one fetch run needs.
type FetchSettings struct {
	Timeout   time.Duration
	Contact   string
	HTTPCache bool
	// HTTPCacheMaxMB is the size limit of the HTTP cache in MiB; 0 selects
	// the default.
	HTTPCacheMaxMB int
	// AllowPrivateAddresses lets sources connect to non-public addresses
	// (sources.SetAllowPrivateAddresses).
	AllowPrivateAddresses bool
	// MaxEventsPerSource is the number of events one source may contribute
	// (sources.SetMaxEventsPerSource); 0 selects the default.
	MaxEventsPerSource int
}

// SiteOptions are the settings of a site build.
func (s Settings) SiteOptions() SiteOptions {
	return SiteOptions{StaticPages: s.StaticPages.Value, Sitemap: s.Sitemap.Value, Embed: s.Embed.Value}
}

// Fetch are the settings of a fetch run.
func (s Settings) Fetch() FetchSettings {
	return FetchSettings{Timeout: s.FetchTimeout.Value, Contact: s.UserAgentContact.Value, HTTPCache: s.HTTPCache.Value, HTTPCacheMaxMB: s.HTTPCacheMaxMB.Value, AllowPrivateAddresses: s.AllowPrivate.Value, MaxEventsPerSource: s.MaxEvents.Value}
}

// Disabled are the monitoring endpoints that are switched off.
func (s Settings) Disabled() Endpoints {
	return Endpoints{PublicHealthz: !s.PublicHealthz.Value, Metrics: !s.Metrics.Value, DetailedStatus: !s.DetailedStatus.Value}
}

// String lists every effective value with its source, for the start-up
// log line.
func (s Settings) String() string {
	return fmt.Sprintf("static pages %t (%s), sitemap %t (%s), embed %t (%s), fetch interval %s (%s), fetch timeout %s (%s), http cache %t (%s), http cache limit %d MiB (%s), user-agent contact %q (%s), private addresses %t (%s), events per source %d (%s), connections %d (%s), connections per client %d (%s), public healthz %t (%s), metrics %t (%s), detailed status %t (%s)",
		s.StaticPages.Value, s.StaticPages.Source,
		s.Sitemap.Value, s.Sitemap.Source,
		s.Embed.Value, s.Embed.Source,
		s.FetchInterval.Value, s.FetchInterval.Source,
		s.FetchTimeout.Value, s.FetchTimeout.Source,
		s.HTTPCache.Value, s.HTTPCache.Source,
		s.HTTPCacheMaxMB.Value, s.HTTPCacheMaxMB.Source,
		s.UserAgentContact.Value, s.UserAgentContact.Source,
		s.AllowPrivate.Value, s.AllowPrivate.Source,
		s.MaxEvents.Value, s.MaxEvents.Source,
		s.MaxConnections.Value, s.MaxConnections.Source,
		s.MaxConnectionsPerClient.Value, s.MaxConnectionsPerClient.Source,
		s.PublicHealthz.Value, s.PublicHealthz.Source,
		s.Metrics.Value, s.Metrics.Source,
		s.DetailedStatus.Value, s.DetailedStatus.Source)
}

// ResolveSettings combines flags, the OL_ variables and instance.json.
// Invalid values are logged and skipped; an OL_ variable that differs from
// a value set in instance.json is logged as a warning. Call it once per
// process, so these lines appear once.
func ResolveSettings(c instance.Config, f Flags) Settings {
	fileInterval := minutesSetting(c.FetchIntervalMinutes, "fetchIntervalMinutes", 0)
	var fileTimeout *time.Duration
	if c.FetchTimeoutMinutes > 0 {
		fileTimeout = minutesSetting(&c.FetchTimeoutMinutes, "fetchTimeoutMinutes", 1)
	}
	var fileContact *string
	if s := strings.TrimSpace(c.UserAgentContact); s != "" {
		fileContact = &s
	}
	var fileMaxEvents *int
	switch n := c.MaxEventsPerSource; {
	case n > 0:
		fileMaxEvents = &n
	case n < 0:
		log.Printf("ignoring invalid instance.json maxEventsPerSource=%d (expected at least 1)", n)
	}
	var fileHTTPCacheMaxMB *int
	switch n := c.HTTPCacheMaxMB; {
	case n > 0:
		fileHTTPCacheMaxMB = &n
	case n < 0:
		log.Printf("ignoring invalid instance.json httpCacheMaxMB=%d (expected at least 1)", n)
	}
	var fileMaxConnections *int
	switch n := c.MaxConnections; {
	case n > 0:
		fileMaxConnections = &n
	case n < 0:
		log.Printf("ignoring invalid instance.json maxConnections=%d (expected at least 1)", n)
	}
	var fileMaxPerClient *int
	switch p := c.MaxConnectionsPerClient; {
	case p != nil && *p >= 0:
		fileMaxPerClient = p
	case p != nil:
		log.Printf("ignoring invalid instance.json maxConnectionsPerClient=%d (expected 0 or more)", *p)
	}
	contactDefault := Setting[string]{Value: strings.TrimSpace(c.BaseURL), Source: "instance.json baseUrl"}
	if contactDefault.Value == "" {
		contactDefault.Source = "default"
	}
	return Settings{
		StaticPages: layers[bool]{
			flagName: "static-pages", flag: f.StaticPages,
			env: EnvStaticPages, parse: parseBool,
			key: "staticPages", file: c.StaticPages,
			def: Setting[bool]{Value: false, Source: "default"},
		}.resolve(),
		Sitemap: layers[bool]{
			flagName: "sitemap", flag: f.Sitemap,
			env: EnvSitemap, parse: parseBool,
			key: "sitemap", file: c.Sitemap,
			def: Setting[bool]{Value: false, Source: "default"},
		}.resolve(),
		Embed: layers[bool]{
			flagName: "embed", flag: f.Embed,
			env: EnvEmbed, parse: parseBool,
			key: "embed", file: c.Embed,
			def: Setting[bool]{Value: false, Source: "default"},
		}.resolve(),
		FetchInterval: layers[time.Duration]{
			flagName: "interval", flag: f.FetchInterval,
			env: EnvFetchInterval, parse: durationParser(0),
			key: "fetchIntervalMinutes", file: fileInterval,
			def: Setting[time.Duration]{Value: defaultFetchPeriod, Source: "default"},
		}.resolve(),
		FetchTimeout: layers[time.Duration]{
			env: EnvFetchTimeout, parse: durationParser(time.Second),
			key: "fetchTimeoutMinutes", file: fileTimeout,
			def: Setting[time.Duration]{Value: instance.DefaultFetchTimeout, Source: "default"},
		}.resolve(),
		HTTPCache: layers[bool]{
			env: EnvHTTPCache, parse: parseBool,
			key: "httpCache", file: c.HTTPCache,
			def: Setting[bool]{Value: true, Source: "default"},
		}.resolve(),
		HTTPCacheMaxMB: layers[int]{
			env: EnvHTTPCacheMaxMB, parse: parsePositiveInt,
			key: "httpCacheMaxMB", file: fileHTTPCacheMaxMB,
			def: Setting[int]{Value: sources.DefaultHTTPCacheMaxBytes >> 20, Source: "default"},
		}.resolve(),
		UserAgentContact: layers[string]{
			env: EnvUserAgentContact, parse: parseText,
			key: "userAgentContact", file: fileContact,
			def: contactDefault,
		}.resolve(),
		AllowPrivate: layers[bool]{
			env: EnvAllowPrivate, parse: parseBool,
			key: "allowPrivateAddresses", file: c.AllowPrivateAddresses,
			def: Setting[bool]{Value: false, Source: "default"},
		}.resolve(),
		MaxEvents: layers[int]{
			env: EnvMaxEvents, parse: parsePositiveInt,
			key: "maxEventsPerSource", file: fileMaxEvents,
			def: Setting[int]{Value: sources.DefaultMaxEventsPerSource, Source: "default"},
		}.resolve(),
		MaxConnections: layers[int]{
			env: EnvMaxConnections, parse: parsePositiveInt,
			key: "maxConnections", file: fileMaxConnections,
			def: Setting[int]{Value: DefaultMaxConnections, Source: "default"},
		}.resolve(),
		MaxConnectionsPerClient: layers[int]{
			env: EnvMaxConnectionsPerClient, parse: parseNonNegativeInt,
			key: "maxConnectionsPerClient", file: fileMaxPerClient,
			def: Setting[int]{Value: DefaultMaxConnectionsPerClient, Source: "default"},
		}.resolve(),
		PublicHealthz: layers[bool]{
			env: EnvPublicHealthz, parse: parseBool,
			key: "publicHealthz", file: c.PublicHealthz,
			def: Setting[bool]{Value: true, Source: "default"},
		}.resolve(),
		Metrics: layers[bool]{
			env: EnvMetrics, parse: parseBool,
			key: "metrics", file: c.Metrics,
			def: Setting[bool]{Value: true, Source: "default"},
		}.resolve(),
		DetailedStatus: layers[bool]{
			env: EnvDetailedStatus, parse: parseBool,
			key: "detailedStatus", file: c.DetailedStatus,
			def: Setting[bool]{Value: true, Source: "default"},
		}.resolve(),
	}
}

// layers are the places one setting can come from. A flag, if the setting
// has one, is passed in by the command; nil fields are not set.
type layers[T comparable] struct {
	flagName string
	flag     *T
	env      string
	parse    func(string) (T, error)
	key      string // field in instance.json
	file     *T
	def      Setting[T]
}

func (l layers[T]) resolve() Setting[T] {
	var fromEnv *T
	if raw := os.Getenv(l.env); raw != "" {
		v, err := l.parse(raw)
		if err != nil {
			log.Printf("ignoring invalid %s=%q (%v)", l.env, raw, err) //nolint:gosec // %q escapes control characters
		} else {
			fromEnv = &v
		}
	}
	var s Setting[T]
	switch {
	case l.flag != nil:
		s = Setting[T]{Value: *l.flag, Source: "-" + l.flagName}
	case fromEnv != nil:
		s = Setting[T]{Value: *fromEnv, Source: l.env}
	case l.file != nil:
		s = Setting[T]{Value: *l.file, Source: "instance.json " + l.key}
	default:
		s = l.def
	}
	if fromEnv != nil && l.file != nil && *fromEnv != *l.file {
		log.Printf("warning: %s=%v and instance.json %s=%v differ; using %v (%s)", l.env, *fromEnv, l.key, *l.file, s.Value, s.Source) //nolint:gosec // values come from the operator's own configuration
	}
	return s
}

// minutesSetting turns a whole-minutes field of instance.json into a
// duration; nil when the field is not set, and when it is below min (with
// a log line).
func minutesSetting(minutes *int, key string, minimum int) *time.Duration {
	if minutes == nil {
		return nil
	}
	if *minutes < minimum {
		log.Printf("ignoring invalid instance.json %s=%d (expected at least %d)", key, *minutes, minimum)
		return nil
	}
	d := time.Duration(*minutes) * time.Minute
	return &d
}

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

// DefaultWebDir is where the container image puts the core frontend.
func DefaultWebDir() string { return EnvOr(EnvWebDir, defaultWebDir) }
