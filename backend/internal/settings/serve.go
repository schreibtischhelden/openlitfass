package settings

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"openlitfass/backend/internal/instance"
)

// Environment variables of the limits of serve's public listener.
const (
	EnvHeaderTimeout       = "OL_HEADER_TIMEOUT"        // serve: time for the request line and headers; instance.json headerTimeoutSeconds
	EnvBodyTimeout         = "OL_BODY_TIMEOUT"          // serve: time for a request body; instance.json bodyTimeoutSeconds
	EnvIdleTimeout         = "OL_IDLE_TIMEOUT"          // serve: keep-alive wait for the next request; instance.json idleTimeoutSeconds
	EnvStallTimeout        = "OL_STALL_TIMEOUT"         // serve: time one write to a client may take; instance.json stallTimeoutSeconds
	EnvCrowdedStallTimeout = "OL_CROWDED_STALL_TIMEOUT" // serve: stall timeout while the listener is crowded; instance.json crowdedStallTimeoutSeconds
	EnvMinRateGrace        = "OL_MIN_RATE_GRACE"        // serve: time before the minimum rate applies to a response; instance.json minRateGraceSeconds
	EnvMinRate             = "OL_MIN_RATE"              // serve: minimum average bytes per second of a response; instance.json minRateBytesPerSecond
	EnvMaxHeaderBytes      = "OL_MAX_HEADER_BYTES"      // serve: size limit of the request line and headers; instance.json maxHeaderBytes
	EnvLogClientIP         = "OL_LOG_CLIENT_IP"         // serve: client addresses in the log: full, truncated or off; instance.json logClientIp
	EnvShutdownDelay       = "OL_SHUTDOWN_DELAY"        // serve: time the site still serves after a stop signal; instance.json shutdownDelaySeconds
)

// Defaults of the limits of the public listener. A fixed write timeout
// would be wrong for the site: a large data/events.json (16 MiB) takes more
// than two minutes on a 1 Mbit/s link. The write deadline is therefore set
// anew for every write: 8 KiB/s (64 kbit/s) after the first minute lets
// that download take up to 35 minutes, and a 400 KiB events.json up to 110 s.
const (
	DefaultHeaderTimeout       = 10 * time.Second
	DefaultBodyTimeout         = 10 * time.Second
	DefaultIdleTimeout         = 3 * time.Minute
	DefaultStallTimeout        = 30 * time.Second
	DefaultCrowdedStallTimeout = 5 * time.Second
	DefaultMinRateGrace        = time.Minute
	DefaultMinRate             = 8 << 10
	DefaultMaxHeaderBytes      = 64 << 10
)

// MaxShutdownDelay bounds the shutdown delay: a minute covers slow health
// probes, and a longer one would outlast any sensible stop timeout.
const MaxShutdownDelay = time.Minute

// Upper and lower bounds of the limits: far above any sensible value, low
// enough that a mistake (seconds for minutes, bytes for KiB) is caught.
const (
	maxServeTimeout   = 24 * time.Hour
	maxMinRate        = 1 << 30
	minMaxHeaderBytes = 1 << 10
	maxMaxHeaderBytes = 16 << 20
)

// Client address logging modes (Settings.LogClientIP).
const (
	LogClientIPFull      = "full"
	LogClientIPTruncated = "truncated"
	LogClientIPOff       = "off"
)

// ServeLimits are the effective limits of serve's public listener.
type ServeLimits struct {
	HeaderTimeout       time.Duration
	BodyTimeout         time.Duration
	IdleTimeout         time.Duration
	StallTimeout        time.Duration
	CrowdedStallTimeout time.Duration
	MinRateGrace        time.Duration
	MinRate             int64
	MaxHeaderBytes      int
}

// serveSettings are the settings of the public listener beyond the
// connection caps; embedded in Settings.
type serveSettings struct {
	HeaderTimeout       Setting[time.Duration]
	BodyTimeout         Setting[time.Duration]
	IdleTimeout         Setting[time.Duration]
	StallTimeout        Setting[time.Duration]
	CrowdedStallTimeout Setting[time.Duration]
	MinRateGrace        Setting[time.Duration]
	MinRate             Setting[int]
	MaxHeaderBytes      Setting[int]
	// LogClientIP is LogClientIPFull, LogClientIPTruncated or LogClientIPOff.
	LogClientIP Setting[string]
	// ShutdownDelay is how long the site still serves after a stop signal,
	// while /healthz already answers 503; 0 closes the site at once.
	ShutdownDelay Setting[time.Duration]
}

// Serve are the limits of serve's public listener.
func (s Settings) Serve() ServeLimits {
	return ServeLimits{
		HeaderTimeout: s.HeaderTimeout.Value, BodyTimeout: s.BodyTimeout.Value, IdleTimeout: s.IdleTimeout.Value,
		StallTimeout: s.StallTimeout.Value, CrowdedStallTimeout: s.CrowdedStallTimeout.Value, MinRateGrace: s.MinRateGrace.Value,
		MinRate: int64(s.MinRate.Value), MaxHeaderBytes: s.MaxHeaderBytes.Value,
	}
}

func (s serveSettings) String() string {
	return fmt.Sprintf("header timeout %s (%s), body timeout %s (%s), idle timeout %s (%s), stall timeout %s (%s), crowded stall timeout %s (%s), minimum rate grace %s (%s), minimum rate %d B/s (%s), header limit %d B (%s), client address in log %s (%s), shutdown delay %s (%s)",
		s.HeaderTimeout.Value, s.HeaderTimeout.Source,
		s.BodyTimeout.Value, s.BodyTimeout.Source,
		s.IdleTimeout.Value, s.IdleTimeout.Source,
		s.StallTimeout.Value, s.StallTimeout.Source,
		s.CrowdedStallTimeout.Value, s.CrowdedStallTimeout.Source,
		s.MinRateGrace.Value, s.MinRateGrace.Source,
		s.MinRate.Value, s.MinRate.Source,
		s.MaxHeaderBytes.Value, s.MaxHeaderBytes.Source,
		s.LogClientIP.Value, s.LogClientIP.Source,
		s.ShutdownDelay.Value, s.ShutdownDelay.Source)
}

func parseLogClientIP(s string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case LogClientIPFull, LogClientIPTruncated, LogClientIPOff:
		return v, nil
	}
	return "", errors.New("want full, truncated or off")
}

// secondsFile turns a whole-seconds field of instance.json into a
// duration; nil when the field is not set, and when it is outside
// 1 s..maxServeTimeout (recorded in r).
func secondsFile(r *resolver, n *int, key string) *time.Duration {
	n = intFile(r, n, key, 1, int(maxServeTimeout/time.Second))
	if n == nil {
		return nil
	}
	d := time.Duration(*n) * time.Second
	return &d
}

func timeoutLayers(r *resolver, env string, file *int, key string, def time.Duration) Setting[time.Duration] {
	return resolve(r, layers[time.Duration]{
		env: env, parse: durationParser(time.Second, maxServeTimeout),
		key: key, file: secondsFile(r, file, key),
		def: Setting[time.Duration]{Value: def, Source: "default"},
	})
}

// resolveShutdownDelay resolves the shutdown delay; flag is the value of
// -shutdown-delay, nil if not given.
func resolveShutdownDelay(r *resolver, c instance.Config, flag *time.Duration) Setting[time.Duration] {
	if flag != nil {
		r.checkFlag("-shutdown-delay", *flag, 0, MaxShutdownDelay)
	}
	var file *time.Duration
	if n := intFile(r, c.ShutdownDelaySeconds, "shutdownDelaySeconds", 0, int(MaxShutdownDelay/time.Second)); n != nil {
		d := time.Duration(*n) * time.Second
		file = &d
	}
	return resolve(r, layers[time.Duration]{
		flagName: "shutdown-delay", flag: flag,
		env: EnvShutdownDelay, parse: durationParser(0, MaxShutdownDelay),
		key: "shutdownDelaySeconds", file: file,
		def: Setting[time.Duration]{Value: 0, Source: "default"},
	})
}

// resolveServe resolves the limits of the public listener, the client
// address logging and the shutdown delay; the flag values are those of f.
func resolveServe(r *resolver, c instance.Config, f Flags) serveSettings {
	logFlag := f.LogClientIP
	var fileLog *string
	if c.LogClientIP != "" {
		if v, err := parseLogClientIP(c.LogClientIP); err != nil {
			r.fail("instance.json logClientIp", c.LogClientIP, err)
		} else {
			fileLog = &v
		}
	}
	var flagLog *string
	if logFlag != nil {
		if v, err := parseLogClientIP(*logFlag); err != nil {
			r.fail("-log-client-ip", *logFlag, err)
		} else {
			flagLog = &v
		}
	}
	return serveSettings{
		ShutdownDelay:       resolveShutdownDelay(r, c, f.ShutdownDelay),
		HeaderTimeout:       timeoutLayers(r, EnvHeaderTimeout, c.HeaderTimeoutSeconds, "headerTimeoutSeconds", DefaultHeaderTimeout),
		BodyTimeout:         timeoutLayers(r, EnvBodyTimeout, c.BodyTimeoutSeconds, "bodyTimeoutSeconds", DefaultBodyTimeout),
		IdleTimeout:         timeoutLayers(r, EnvIdleTimeout, c.IdleTimeoutSeconds, "idleTimeoutSeconds", DefaultIdleTimeout),
		StallTimeout:        timeoutLayers(r, EnvStallTimeout, c.StallTimeoutSeconds, "stallTimeoutSeconds", DefaultStallTimeout),
		CrowdedStallTimeout: timeoutLayers(r, EnvCrowdedStallTimeout, c.CrowdedStallTimeoutSeconds, "crowdedStallTimeoutSeconds", DefaultCrowdedStallTimeout),
		MinRateGrace:        timeoutLayers(r, EnvMinRateGrace, c.MinRateGraceSeconds, "minRateGraceSeconds", DefaultMinRateGrace),
		MinRate: resolve(r, layers[int]{
			env: EnvMinRate, parse: intParser(1, maxMinRate),
			key: "minRateBytesPerSecond", file: intFile(r, c.MinRateBytesPerSecond, "minRateBytesPerSecond", 1, maxMinRate),
			def: Setting[int]{Value: DefaultMinRate, Source: "default"},
		}),
		MaxHeaderBytes: resolve(r, layers[int]{
			env: EnvMaxHeaderBytes, parse: intParser(minMaxHeaderBytes, maxMaxHeaderBytes),
			key: "maxHeaderBytes", file: intFile(r, c.MaxHeaderBytes, "maxHeaderBytes", minMaxHeaderBytes, maxMaxHeaderBytes),
			def: Setting[int]{Value: DefaultMaxHeaderBytes, Source: "default"},
		}),
		LogClientIP: resolve(r, layers[string]{
			flagName: "log-client-ip", flag: flagLog,
			env: EnvLogClientIP, parse: parseLogClientIP,
			key: "logClientIp", file: fileLog,
			def: Setting[string]{Value: LogClientIPTruncated, Source: "default"},
		}),
	}
}
