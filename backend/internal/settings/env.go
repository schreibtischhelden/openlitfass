// Package settings resolves what the commands take from flags, OL_
// variables and instance.json (Resolve), and holds the names of the
// variables and the version of the build.
package settings

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"openlitfass/backend/internal/httpfetch"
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
	EnvHealthAddr              = "OL_HEALTH_ADDR"                // serve: listen address for a /healthz outside the connection cap; unset = 127.0.0.1:8081, empty = off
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
	// websites (see site/embed.go).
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
// (Resolve), in this order: flag, OL_ variable, instance.json,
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
	LogFormat               Setting[string]
	LogLevel                Setting[string]
	serveSettings
	// Conflicts are the OL_ variables that differ from a value set in
	// instance.json (the variable wins); see LogConflicts.
	Conflicts []Conflict
	// Ignored are the values that were left out because they cannot be used
	// (only the User-Agent contact); see LogIgnored.
	Ignored []Ignored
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
	// LogClientIP is -log-client-ip: full, truncated or off.
	LogClientIP *string
	// ShutdownDelay is -shutdown-delay.
	ShutdownDelay *time.Duration
	// LogFormat is -log-format: text or json.
	LogFormat *string
	// LogLevel is -log-level: debug, info, warn or error.
	LogLevel *string
}

// Fetch holds the settings one fetch run needs.
type Fetch struct {
	Timeout   time.Duration
	Contact   string
	HTTPCache bool
	// HTTPCacheMaxMB is the size limit of the HTTP cache in MiB; 0 selects
	// the default.
	HTTPCacheMaxMB int
	// AllowPrivateAddresses lets sources connect to non-public addresses
	// (httpfetch.WithPrivateAddresses).
	AllowPrivateAddresses bool
	// MaxEventsPerSource is the number of events one source may contribute
	// (sources.Run.MaxEvents); 0 selects the default.
	MaxEventsPerSource int
}

// SiteOptions are the settings of a site build.
func (s Settings) SiteOptions() SiteOptions {
	return SiteOptions{StaticPages: s.StaticPages.Value, Sitemap: s.Sitemap.Value, Embed: s.Embed.Value}
}

// Fetch returns the settings of a fetch run.
func (s Settings) Fetch() Fetch {
	return Fetch{Timeout: s.FetchTimeout.Value, Contact: s.UserAgentContact.Value, HTTPCache: s.HTTPCache.Value, HTTPCacheMaxMB: s.HTTPCacheMaxMB.Value, AllowPrivateAddresses: s.AllowPrivate.Value, MaxEventsPerSource: s.MaxEvents.Value}
}

// Disabled are the monitoring endpoints that are switched off.
func (s Settings) Disabled() Endpoints {
	return Endpoints{PublicHealthz: !s.PublicHealthz.Value, Metrics: !s.Metrics.Value, DetailedStatus: !s.DetailedStatus.Value}
}

// String lists every effective value with its source, for the start-up
// log line.
func (s Settings) String() string {
	return fmt.Sprintf("static pages %t (%s), sitemap %t (%s), embed %t (%s), fetch interval %s (%s), fetch timeout %s (%s), http cache %t (%s), http cache limit %d MiB (%s), user-agent contact %q (%s), private addresses %t (%s), events per source %d (%s), connections %d (%s), connections per client %d (%s), public healthz %t (%s), metrics %t (%s), detailed status %t (%s), log format %s (%s), log level %s (%s), %s",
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
		s.DetailedStatus.Value, s.DetailedStatus.Source,
		s.LogFormat.Value, s.LogFormat.Source,
		s.LogLevel.Value, s.LogLevel.Source, s.serveSettings)
}

// Resolve combines flags, the OL_ variables and instance.json.
// An invalid value on any layer is an error; all of them are reported
// together (errors.Join), each naming the setting, the layer and the value.
// An OL_ variable that differs from a value set in instance.json is recorded
// in Conflicts; the command logs them once (LogConflicts).
func Resolve(c instance.Config, f Flags) (Settings, error) {
	var r resolver
	if f.FetchInterval != nil {
		r.checkFlag("-interval", *f.FetchInterval, 0, maxDurationSetting)
	}
	file := readFileValues(&r, c)
	var s Settings
	resolveSite(&r, c, f, file, &s)
	resolveFetch(&r, c, file, &s)
	resolveMonitoring(&r, c, file, &s)
	s.serveSettings = resolveServe(&r, c, f)
	s.LogFormat, s.LogLevel = resolveLog(&r, c, f)
	if raw := os.Getenv(EnvUpdateCheck); raw != "" {
		if _, err := parseBool(raw); err != nil {
			r.fail(EnvUpdateCheck, raw, err)
		}
	}
	if err := r.err(); err != nil {
		return Settings{}, err
	}
	s.Conflicts = r.conflicts
	s.Ignored = r.ignored
	return s, nil
}

// fileValues are the instance.json values that are checked or converted
// before they become a layer; nil when not set or invalid.
type fileValues struct {
	interval       *time.Duration
	timeout        *time.Duration
	maxEvents      *int
	httpCacheMaxMB *int
	maxConnections *int
	maxPerClient   *int
}

// readFileValues checks and converts the instance.json values of c,
// recording invalid ones in r.
func readFileValues(r *resolver, c instance.Config) fileValues {
	var v fileValues
	v.interval = minutesSetting(r, c.FetchIntervalMinutes, "fetchIntervalMinutes", 0)
	if c.FetchTimeoutMinutes != 0 {
		v.timeout = minutesSetting(r, &c.FetchTimeoutMinutes, "fetchTimeoutMinutes", 1)
	}
	v.maxEvents = optionalIntFile(r, c.MaxEventsPerSource, "maxEventsPerSource", 1, maxEventsPerSourceCap)
	v.httpCacheMaxMB = optionalIntFile(r, c.HTTPCacheMaxMB, "httpCacheMaxMB", 1, maxHTTPCacheMaxMB)
	v.maxConnections = optionalIntFile(r, c.MaxConnections, "maxConnections", 1, maxConnectionsCap)
	v.maxPerClient = intFile(r, c.MaxConnectionsPerClient, "maxConnectionsPerClient", 0, maxConnectionsCap)
	return v
}

// resolveSite resolves the settings of the built site and the fetch
// interval into s.
func resolveSite(r *resolver, c instance.Config, f Flags, file fileValues, s *Settings) {
	s.StaticPages = resolve(r, layers[bool]{
		flagName: "static-pages", flag: f.StaticPages,
		env: EnvStaticPages, parse: parseBool,
		key: "staticPages", file: c.StaticPages,
		def: Setting[bool]{Value: false, Source: "default"},
	})
	s.Sitemap = resolve(r, layers[bool]{
		flagName: "sitemap", flag: f.Sitemap,
		env: EnvSitemap, parse: parseBool,
		key: "sitemap", file: c.Sitemap,
		def: Setting[bool]{Value: false, Source: "default"},
	})
	s.Embed = resolve(r, layers[bool]{
		flagName: "embed", flag: f.Embed,
		env: EnvEmbed, parse: parseBool,
		key: "embed", file: c.Embed,
		def: Setting[bool]{Value: false, Source: "default"},
	})
	s.FetchInterval = resolve(r, layers[time.Duration]{
		flagName: "interval", flag: f.FetchInterval,
		env: EnvFetchInterval, parse: durationParser(0, maxDurationSetting),
		key: "fetchIntervalMinutes", file: file.interval,
		def: Setting[time.Duration]{Value: defaultFetchPeriod, Source: "default"},
	})
}

// resolveFetch resolves the settings of a fetch run into s.
func resolveFetch(r *resolver, c instance.Config, file fileValues, s *Settings) {
	s.FetchTimeout = resolve(r, layers[time.Duration]{
		env: EnvFetchTimeout, parse: durationParser(time.Second, maxDurationSetting),
		key: "fetchTimeoutMinutes", file: file.timeout,
		def: Setting[time.Duration]{Value: instance.DefaultFetchTimeout, Source: "default"},
	})
	s.HTTPCache = resolve(r, layers[bool]{
		env: EnvHTTPCache, parse: parseBool,
		key: "httpCache", file: c.HTTPCache,
		def: Setting[bool]{Value: true, Source: "default"},
	})
	s.HTTPCacheMaxMB = resolve(r, layers[int]{
		env: EnvHTTPCacheMaxMB, parse: intParser(1, maxHTTPCacheMaxMB),
		key: "httpCacheMaxMB", file: file.httpCacheMaxMB,
		def: Setting[int]{Value: httpfetch.DefaultHTTPCacheMaxBytes >> 20, Source: "default"},
	})
	s.UserAgentContact = resolveContact(r, c)
	s.AllowPrivate = resolve(r, layers[bool]{
		env: EnvAllowPrivate, parse: parseBool,
		key: "allowPrivateAddresses", file: c.AllowPrivateAddresses,
		def: Setting[bool]{Value: false, Source: "default"},
	})
	s.MaxEvents = resolve(r, layers[int]{
		env: EnvMaxEvents, parse: intParser(1, maxEventsPerSourceCap),
		key: "maxEventsPerSource", file: file.maxEvents,
		def: Setting[int]{Value: sources.DefaultMaxEventsPerSource, Source: "default"},
	})
}

// resolveContact resolves the contact of the User-Agent. Unlike other
// settings, a value that is not accepted does not stop the start: the contact
// was free text before, and an update must not take a running site down over
// it. It is recorded in r and the next place is used. A blank OL_ variable is
// an error, as for every text.
func resolveContact(r *resolver, c instance.Config) Setting[string] {
	raw := os.Getenv(EnvUserAgentContact)
	if raw != "" {
		if _, err := parseText(raw); err != nil {
			r.fail(EnvUserAgentContact, raw, err)
		}
	}
	l := layers[string]{
		env: EnvUserAgentContact, key: "userAgentContact",
		file: r.contact("instance.json userAgentContact", c.UserAgentContact),
		def:  Setting[string]{Source: "default"},
	}
	fromEnv := r.contact(EnvUserAgentContact, raw)
	// baseUrl is only checked, and complained about, when it would be used.
	if fromEnv == nil && l.file == nil {
		if v := r.contact("instance.json baseUrl", c.BaseURL); v != nil {
			l.def = Setting[string]{Value: *v, Source: "instance.json baseUrl"}
		}
	}
	return pick(r, l, fromEnv)
}

// resolveMonitoring resolves the connection limits and the monitoring
// endpoints into s.
func resolveMonitoring(r *resolver, c instance.Config, file fileValues, s *Settings) {
	s.MaxConnections = resolve(r, layers[int]{
		env: EnvMaxConnections, parse: intParser(1, maxConnectionsCap),
		key: "maxConnections", file: file.maxConnections,
		def: Setting[int]{Value: DefaultMaxConnections, Source: "default"},
	})
	s.MaxConnectionsPerClient = resolve(r, layers[int]{
		env: EnvMaxConnectionsPerClient, parse: intParser(0, maxConnectionsCap),
		key: "maxConnectionsPerClient", file: file.maxPerClient,
		def: Setting[int]{Value: DefaultMaxConnectionsPerClient, Source: "default"},
	})
	s.PublicHealthz = resolve(r, layers[bool]{
		env: EnvPublicHealthz, parse: parseBool,
		key: "publicHealthz", file: c.PublicHealthz,
		def: Setting[bool]{Value: true, Source: "default"},
	})
	s.Metrics = resolve(r, layers[bool]{
		env: EnvMetrics, parse: parseBool,
		key: "metrics", file: c.Metrics,
		def: Setting[bool]{Value: true, Source: "default"},
	})
	s.DetailedStatus = resolve(r, layers[bool]{
		env: EnvDetailedStatus, parse: parseBool,
		key: "detailedStatus", file: c.DetailedStatus,
		def: Setting[bool]{Value: true, Source: "default"},
	})
}

// resolver collects the invalid values found while resolving, so all of
// them are reported at once.
type resolver struct {
	errs      []error
	conflicts []Conflict
	ignored   []Ignored
}

// contact returns value, trimmed, if it may be the contact of the
// User-Agent, else nil. A value that is set but not accepted is recorded.
func (r *resolver) contact(source, value string) *string {
	if value = strings.TrimSpace(value); value == "" {
		return nil
	}
	if err := httpfetch.CheckContact(value); err != nil {
		r.ignored = append(r.ignored, Ignored{Source: source, Value: excerpt(value), Reason: err.Error()})
		return nil
	}
	return &value
}

// fail records an invalid value of the setting name (a flag, an OL_
// variable or an instance.json field).
func (r *resolver) fail(name string, value any, why error) {
	r.errs = append(r.errs, fmt.Errorf("%s: invalid value %q (%w)", name, fmt.Sprint(value), why))
}

func (r *resolver) err() error { return errors.Join(r.errs...) }

// checkFlag records a flag value outside minimum..maximum.
func (r *resolver) checkFlag(name string, d, minimum, maximum time.Duration) {
	if d < minimum || d > maximum {
		r.fail(name, d, errors.New(wantDuration(minimum, maximum)))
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

func resolve[T comparable](r *resolver, l layers[T]) Setting[T] {
	var fromEnv *T
	if raw := os.Getenv(l.env); raw != "" {
		v, err := l.parse(raw)
		if err != nil {
			r.fail(l.env, raw, err)
		} else {
			fromEnv = &v
		}
	}
	return pick(r, l, fromEnv)
}

// pick takes the value of the first layer that has one, with the already
// parsed value of the OL_ variable in fromEnv, and records a conflict.
func pick[T comparable](r *resolver, l layers[T], fromEnv *T) Setting[T] {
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
		r.conflicts = append(r.conflicts, Conflict{
			Env: l.env, EnvValue: fmt.Sprint(*fromEnv), Key: l.key, FileValue: fmt.Sprint(*l.file),
			Value: fmt.Sprint(s.Value), Source: s.Source,
		})
	}
	return s
}

// minutesSetting turns a whole-minutes field of instance.json into a
// duration; nil when the field is not set, and when it is outside
// minimum..maxIntervalMinutes (recorded in r).
func minutesSetting(r *resolver, minutes *int, key string, minimum int) *time.Duration {
	n := intFile(r, minutes, key, minimum, maxIntervalMinutes)
	if n == nil {
		return nil
	}
	d := time.Duration(*n) * time.Minute
	return &d
}

// intFile returns n if it is within minimum..maximum, else nil, recording
// the invalid value of the instance.json field key in r.
func intFile(r *resolver, n *int, key string, minimum, maximum int) *int {
	if n == nil {
		return nil
	}
	if *n < minimum || *n > maximum {
		r.fail("instance.json "+key, *n, errors.New(wantInt(minimum, maximum)))
		return nil
	}
	return n
}

// optionalIntFile is intFile for an instance.json field whose zero value
// means "not set".
func optionalIntFile(r *resolver, n int, key string, minimum, maximum int) *int {
	if n == 0 {
		return nil
	}
	return intFile(r, &n, key, minimum, maximum)
}

// DefaultMaxConnections is the number of connections the public listener
// holds open at a time unless the instance sets another one (instance.json
// maxConnections, OL_MAX_CONNECTIONS). A connection that is sent a large
// data/events.json and does not read it costs up to about 300 KiB of socket
// buffers and memory; 256 of them fit into a container with 300 MiB next
// to a fetch run and a site build.
const DefaultMaxConnections = 256

// DefaultMaxConnectionsPerClient is the number of connections one public
// client address may hold while the listener is crowded unless the
// instance sets another one (instance.json maxConnectionsPerClient,
// OL_MAX_CONNECTIONS_PER_CLIENT; 0 switches the limit off). Browsers open
// up to six connections to a site, so 16 leave room for a few people
// behind one NAT address even at the busiest moment.
const DefaultMaxConnectionsPerClient = 16
