package instance

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/strictjson"
)

// Config is the content of <instance>/instance.json.
type Config struct {
	// SchemaVersion is the core version whose format the instance matches,
	// such as "0.16.0"; missing counts as 0.15.0. CheckSchema compares it;
	// Migrate sets it to MinSchemaVersion for an older instance.
	SchemaVersion string `json:"schemaVersion,omitempty"`
	// Name is the short brand name shown in the header, e.g. "Musterstadt-Termine".
	Name string `json:"name"`
	// Title is the HTML <title>, e.g. "Musterstadt-Termine – Veranstaltungen in Musterstadt".
	// Defaults to Name.
	Title string `json:"title,omitempty"`
	// Description is the HTML meta description.
	Description string `json:"description,omitempty"`
	// Texts are Title and Description in further languages, by
	// language ("en"). A language without an entry, or a field without a
	// text, has the plain one above (see In).
	Texts map[string]Translation `json:"translations,omitempty"`
	// BaseURL is the public URL of the site, e.g. "https://termine.musterstadt.example".
	// Used as fallback link for events without their own URL. Optional.
	BaseURL string `json:"baseUrl,omitempty"`
	// Timezone is the IANA zone all event times are expressed in.
	// Defaults to model.DefaultTimezone.
	Timezone string `json:"timezone,omitempty"`
	// Language is the default interface language, a BCP 47 tag such as "en"
	// or "de-AT". Defaults to DefaultLanguage; OL_LANGUAGE and -language
	// override it.
	Language string `json:"language,omitempty"`
	// Languages lists further interface languages the site offers, out of
	// InterfaceLanguages; OL_LANGUAGES and -languages override it.
	Languages []string `json:"languages,omitempty"`
	// ContentLanguage is the language of the texts of this instance and of
	// the events whose source or inbox file names none, a BCP 47 tag.
	// Defaults to Language; OL_CONTENT_LANGUAGE and -content-language
	// override it.
	ContentLanguage string `json:"contentLanguage,omitempty"`
	// ThemeColor is the <meta name="theme-color"> value and the PWA
	// manifest's theme/background color. Optional.
	ThemeColor string `json:"themeColor,omitempty"`
	// ShortName is the PWA app name under the home-screen icon (max ~12
	// characters). Defaults to Name.
	ShortName string `json:"shortName,omitempty"`
	// About is the intro text on the frontend's "Über" page. Plain text,
	// blank lines separate paragraphs.
	About string `json:"about,omitempty"`
	// ImprintURL / PrivacyURL link the legally required Impressum and
	// Datenschutzerklärung. Can be absolute or relative to the site (e.g.
	// "impressum.html" placed in site/).
	ImprintURL string `json:"imprintUrl,omitempty"`
	PrivacyURL string `json:"privacyUrl,omitempty"`
	// SubmitURL is where people can report an event that's missing (a
	// form, a mailto: link, ...). Shown on the page about the site. Optional.
	SubmitURL string `json:"submitUrl,omitempty"`
	// IssuesURL is the instance's issue tracker for errors and wishes about
	// this site (events, sources, places), e.g.
	// "https://git.musterstadt.example/termine/issues". Shown on the
	// page about the site next to the openLitfass tracker. For a GitHub tracker the page
	// links straight to the bug.yml / feature.yml issue forms. Optional.
	IssuesURL string `json:"issuesUrl,omitempty"`
	// FuzzyMerge also merges events from different sources whose titles
	// are worded differently ("Sweeney Todd" and "Sweeney Todd:
	// Kaisersaal-Spezial" at the same date and time). Off by default: the
	// exact match on date, start time and title never merges different
	// events by mistake. See merge.Fuzzy for the rules.
	FuzzyMerge bool `json:"fuzzyMerge,omitempty"`
	// MapArea is the area of the instance. Maps end at its edge, and the
	// workflow render-map.yml renders the tiles for it. Without it the maps
	// have no edge.
	MapArea *MapArea `json:"mapArea,omitempty"`
	// MapMinZoom and MapMaxZoom are the zoom levels of the maps, 0 (the
	// world) to MaxMapZoom; see MapZoom for the defaults.
	MapMinZoom *int `json:"mapMinZoom,omitempty"`
	MapMaxZoom *int `json:"mapMaxZoom,omitempty"`
	// MapBorder is the OpenStreetMap relation of the place whose border the
	// maps show, 0 for none. render-map.yml fetches its outline.
	MapBorder int `json:"mapBorder,omitempty"`

	// The settings below can also be set as OL_ environment variables,
	// which win over instance.json (resolved by settings.Resolve).

	// StaticPages renders a page per event, month and place and pre-renders
	// the lists of the app. Off by default; OL_STATIC_PAGES overrides it.
	StaticPages *bool `json:"staticPages,omitempty"`
	// Sitemap writes sitemap.xml and robots.txt; needs BaseURL. Off by
	// default; OL_SITEMAP_GENERATOR overrides it.
	Sitemap *bool `json:"sitemap,omitempty"`
	// Embed writes embed.html per language, a slim event list that other websites can
	// show in an iframe (filters as URL parameters). Off by default;
	// OL_EMBED overrides it.
	Embed *bool `json:"embed,omitempty"`
	// MapTiles is the address of the map tiles with the placeholders {z}, {x}
	// and {y}: an https URL, or a path within the site for tiles of its own
	// ("tiles/{z}/{x}/{y}.webp"), which no visitor needs to ask a third party
	// for. Defaults to the servers of OpenStreetMap; OL_MAP_TILES overrides it.
	MapTiles string `json:"mapTiles,omitempty"`
	// FetchIntervalMinutes is how often serve fetches; 0 only serves (data
	// updated elsewhere). A pointer, so 0 differs from "not set". Defaults
	// to 360; OL_FETCH_INTERVAL overrides it.
	FetchIntervalMinutes *int `json:"fetchIntervalMinutes,omitempty"`
	// FetchTimeoutMinutes limits one whole fetch run, in which the sources
	// are fetched one after another. Defaults to 5; raise it for instances
	// with many sources or sources that pace their requests
	// (requestDelaySeconds). OL_FETCH_TIMEOUT overrides it.
	FetchTimeoutMinutes int `json:"fetchTimeoutMinutes,omitempty"`
	// UserAgentContact is added to the User-Agent of every source request,
	// so site operators can see which instance is fetching, e.g.
	// "openLitfass/0.9.0 (+https://openlitfass.org; +https://termine.musterstadt.example)".
	// A URL or mailto: address; other text is sent too, with a warning.
	// Defaults to BaseURL; OL_USER_AGENT_CONTACT overrides it.
	UserAgentContact string `json:"userAgentContact,omitempty"`
	// HTTPCache keeps source responses in cache/http/ and asks the
	// servers whether they changed (conditional requests), so unchanged
	// feeds and pages are not downloaded again. Defaults to true;
	// OL_HTTP_CACHE overrides it.
	HTTPCache *bool `json:"httpCache,omitempty"`
	// HTTPCacheMaxMB limits the size of cache/http/ in MiB; after every
	// fetch run the least recently used entries go until it fits. Defaults
	// to 256; OL_HTTP_CACHE_MAX_MB overrides it.
	HTTPCacheMaxMB int `json:"httpCacheMaxMB,omitempty"`
	// AllowPrivateAddresses lets sources connect to loopback, private and
	// link-local addresses (127.0.0.1, 10.x, 192.168.x, 169.254.x, …), for
	// sources in the operator's own network. Off by default, so that a
	// redirect or a link in a publisher's feed cannot reach internal
	// services; OL_ALLOW_PRIVATE_ADDRESSES overrides it.
	AllowPrivateAddresses *bool `json:"allowPrivateAddresses,omitempty"`
	// MaxEventsPerSource is the number of events one source may contribute
	// to a run; a source with more keeps the ones with the earliest dates,
	// and one that delivers more than ten times as many items fails.
	// Defaults to DefaultMaxEventsPerSource;
	// OL_MAX_EVENTS_PER_SOURCE overrides it.
	MaxEventsPerSource int `json:"maxEventsPerSource,omitempty"`
	// DaysAhead is how many days ahead of today events are kept, for every
	// source that sets no "daysAhead" of its own. Unset means no limit
	// (wcs and the recurring events of iCal keep their own fallbacks);
	// -days-ahead and OL_DAYS_AHEAD override it.
	DaysAhead int `json:"daysAhead,omitempty"`
	// DefaultDuration is how long, in minutes, an event with a start time and
	// neither an end nor a duration is taken to last, for every source that
	// sets no "defaultDuration" of its own. Unset means none;
	// -default-duration and OL_DEFAULT_DURATION override it.
	DefaultDuration int `json:"defaultDuration,omitempty"`
	// DurationStep is what assumed durations are rounded up to, in minutes (0 =
	// not rounded). Unset means 15; -duration-step and OL_DURATION_STEP
	// override it.
	DurationStep *int `json:"durationStep,omitempty"`
	// DurationExtra is added, in minutes, to durations read from a source
	// before rounding, for example for advertising. Unset means none;
	// -duration-extra and OL_DURATION_EXTRA override it.
	DurationExtra *int `json:"durationExtra,omitempty"`
	// ShowEstimatedEnd shows the start plus the duration as the end of events
	// without one. Off by default, then the duration only decides whether an
	// event runs or has ended; OL_SHOW_ESTIMATED_END overrides it.
	ShowEstimatedEnd *bool `json:"showEstimatedEnd,omitempty"`
	// MaxConnections is the number of connections serve holds open at a
	// time on the site's port. Further visitors wait until one is free;
	// idle connections are closed to make room. Defaults to 256, which
	// suits a container with 300 MiB of memory; OL_MAX_CONNECTIONS
	// overrides it.
	MaxConnections int `json:"maxConnections,omitempty"`
	// MaxConnectionsPerClient is the number of connections one public client
	// address may hold on the site's port while it is crowded (more than
	// fifteen sixteenths of MaxConnections open); further ones get a 503 at
	// once instead of waiting. Loopback, private and link-local addresses
	// (reverse proxies, container networks) are exempt. Defaults to 16; 0
	// switches the limit off: set it behind Cloudflare, another CDN or a
	// reverse proxy that reaches serve from a public address, where many
	// visitors share a few addresses. OL_MAX_CONNECTIONS_PER_CLIENT overrides it.
	MaxConnectionsPerClient *int `json:"maxConnectionsPerClient,omitempty"`
	// HeaderTimeoutSeconds is the time a client has for the request line and
	// headers (default 10); OL_HEADER_TIMEOUT overrides it.
	HeaderTimeoutSeconds *int `json:"headerTimeoutSeconds,omitempty"`
	// BodyTimeoutSeconds is the time for a request body (default 10);
	// OL_BODY_TIMEOUT overrides it.
	BodyTimeoutSeconds *int `json:"bodyTimeoutSeconds,omitempty"`
	// IdleTimeoutSeconds is how long a keep-alive connection may wait for its
	// next request (default 180); OL_IDLE_TIMEOUT overrides it.
	IdleTimeoutSeconds *int `json:"idleTimeoutSeconds,omitempty"`
	// StallTimeoutSeconds is the time one write to a client may take before
	// the connection is cut (default 30); OL_STALL_TIMEOUT overrides it.
	StallTimeoutSeconds *int `json:"stallTimeoutSeconds,omitempty"`
	// CrowdedStallTimeoutSeconds replaces StallTimeoutSeconds while the site's
	// port is crowded (default 5); OL_CROWDED_STALL_TIMEOUT overrides it.
	CrowdedStallTimeoutSeconds *int `json:"crowdedStallTimeoutSeconds,omitempty"`
	// MinRateGraceSeconds is the time before MinRateBytesPerSecond applies to
	// a response (default 60); OL_MIN_RATE_GRACE overrides it.
	MinRateGraceSeconds *int `json:"minRateGraceSeconds,omitempty"`
	// MinRateBytesPerSecond is the average rate a response must reach after
	// the grace period (default 8192); OL_MIN_RATE overrides it.
	MinRateBytesPerSecond *int `json:"minRateBytesPerSecond,omitempty"`
	// MaxHeaderBytes caps the request line and headers (default 65536);
	// OL_MAX_HEADER_BYTES overrides it.
	MaxHeaderBytes *int `json:"maxHeaderBytes,omitempty"`
	// LogClientIP says how serve logs client addresses: "full",
	// "truncated" (IPv4 to /24, IPv6 to /48) or "off". Defaults to
	// "truncated"; OL_LOG_CLIENT_IP and -log-client-ip override it.
	LogClientIP string `json:"logClientIp,omitempty"`
	// ShutdownDelaySeconds is how long serve keeps serving the site after
	// SIGTERM or SIGINT while /healthz already answers 503, so a load
	// balancer can take the instance out first (0 to 60, default 0);
	// OL_SHUTDOWN_DELAY and -shutdown-delay override it.
	ShutdownDelaySeconds *int `json:"shutdownDelaySeconds,omitempty"`
	// LogFormat is the format of the log of every command: "text"
	// (key=value lines, the default) or "json" (one object per line);
	// OL_LOG_FORMAT and -log-format override it.
	LogFormat string `json:"logFormat,omitempty"`
	// LogLevel is the lowest level the log shows: "debug", "info" (the
	// default), "warn" or "error"; OL_LOG_LEVEL and -log-level override it.
	LogLevel string `json:"logLevel,omitempty"`
	// PublicHealthz serves /healthz on the site's port, saying only
	// whether the site is up. Defaults to true; switch it off when nothing
	// outside needs it. The image's HEALTHCHECK uses a listener of its own
	// (OL_HEALTH_ADDR) and keeps working. OL_PUBLIC_HEALTHZ overrides it.
	PublicHealthz *bool `json:"publicHealthz,omitempty"`
	// Metrics serves /metrics on the metrics listener (OL_METRICS_ADDR;
	// without it there is no such listener). Defaults to true; OL_METRICS
	// overrides it.
	Metrics *bool `json:"metrics,omitempty"`
	// DetailedStatus serves the detailed /healthz (last fetch, errors,
	// failed sources) on the metrics listener. Defaults to true;
	// OL_DETAILED_STATUS overrides it.
	DetailedStatus *bool `json:"detailedStatus,omitempty"`
	// ShowVersion shows the running openLitfass version in the footer of
	// the site ("openLitfass 0.10.0"). Off by default: a public version
	// number tells everyone which instances run an outdated release.
	ShowVersion bool `json:"showVersion,omitempty"`
}

// Translation holds the texts of the instance in one language.
type Translation struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// In returns c with Title and Description of the language of tag.
func (c Config) In(tag string) Config {
	t := c.Texts[langtag.Base(tag)]
	c.Title = cmp.Or(t.Title, c.Title)
	c.Description = cmp.Or(t.Description, c.Description)
	return c
}

// checkTranslations checks that the languages of "translations" are primary
// subtags, as In looks them up.
func (c Config) checkTranslations() error {
	for lang := range c.Texts {
		if _, err := langtag.Parse(lang); err != nil || lang != langtag.Base(lang) {
			return fmt.Errorf(`translations: want a language such as "en", got %q`, lang)
		}
	}
	return nil
}

// DefaultFetchTimeout is the time limit of a fetch run when neither
// OL_FETCH_TIMEOUT nor fetchTimeoutMinutes is set.
const DefaultFetchTimeout = 5 * time.Minute

// DefaultMaxEventsPerSource is the number of events one source may
// contribute to a run unless the instance sets another one
// (instance.json maxEventsPerSource, OL_MAX_EVENTS_PER_SOURCE).
const DefaultMaxEventsPerSource = 5000

// DefaultHTTPCacheMaxBytes is the size limit of the HTTP response cache
// unless the instance sets one.
const DefaultHTTPCacheMaxBytes = 256 << 20

// Instance is a loaded instance directory.
type Instance struct {
	Dir    string
	Config Config
	// Location is the zone of Config.Timezone (model.DefaultTimezone if
	// unset), loaded and checked by Load.
	Location *time.Location

	// themeRenames are the renames of an outdated theme (Migrate).
	themeRenames []map[string]string
}

// Load reads <dir>/instance.json. It is required: without it there is no
// way to tell an instance directory from any other directory, and running
// fetch against the wrong directory would write status fields and delete
// inbox files in places it shouldn't.
func Load(dir string) (Instance, error) {
	path := filepath.Join(dir, "instance.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return Instance{}, fmt.Errorf("read %s: %w (is %q an instance directory?)", path, err, dir)
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return Instance{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := strictjson.Check(data, &c); err != nil {
		return Instance{}, fmt.Errorf("%s: %w", path, err)
	}
	if strings.TrimSpace(c.Name) == "" {
		return Instance{}, fmt.Errorf(`%s: "name" is required`, path)
	}
	loc, err := model.LoadLocation(c.Timezone)
	if err != nil {
		return Instance{}, fmt.Errorf(`%s: "timezone": %w`, path, err)
	}
	if err := c.checkMap(); err != nil {
		return Instance{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.checkTranslations(); err != nil {
		return Instance{}, fmt.Errorf("%s: %w", path, err)
	}
	if c.Title == "" {
		c.Title = c.Name
	}
	if c.ShortName == "" {
		c.ShortName = c.Name
	}
	return Instance{Dir: dir, Config: c, Location: loc}, nil
}

// Path joins elem onto the instance directory.
func (i Instance) Path(elem ...string) string {
	return filepath.Join(append([]string{i.Dir}, elem...)...)
}

// SourcesDir holds one configuration file per source (sources/*.json).
func (i Instance) SourcesDir() string { return i.Path("sources") }

// InboxDir holds the hand-written event files (inbox/*.json).
func (i Instance) InboxDir() string { return i.Path("inbox") }

// CategoryRegistry is the category file (categories.json).
func (i Instance) CategoryRegistry() string { return i.Path("categories.json") }

// HolidaysFile holds the named day lists (holidays.json).
func (i Instance) HolidaysFile() string { return i.Path("holidays.json") }

// SiteDir holds the instance's theme, logo and pages (site/).
func (i Instance) SiteDir() string { return i.Path("site") }

// DataDir holds the files fetch generates (data/), committed with the
// instance.
func (i Instance) DataDir() string { return i.Path("data") }

// EventsOutput is the events file fetch writes (data/events.json).
func (i Instance) EventsOutput() string { return i.Path("data", "events.json") }

// CategoriesOutput is the category menu fetch writes
// (data/categories.json).
func (i Instance) CategoriesOutput() string { return i.Path("data", "categories.json") }

// HTTPCacheDir holds the HTTP cache of the sources. It is neither
// committed (instances gitignore cache/) nor part of the built site.
func (i Instance) HTTPCacheDir() string { return i.Path("cache", "http") }

// AddressIndex is the index fetch looks addresses up in (see package
// addresses). The workflow that renders the map makes it; like the rest of
// cache/ it is neither committed nor published.
func (i Instance) AddressIndex() string { return i.Path("cache", "addresses.json") }

// Dir resolves the instance directory: the first command-line argument if
// given, else $OL_INSTANCE_DIR, else the current directory.
func Dir(args []string) string {
	if len(args) > 0 && args[0] != "" {
		return args[0]
	}
	if v := os.Getenv("OL_INSTANCE_DIR"); v != "" {
		return v
	}
	return "."
}
