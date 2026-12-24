package settings

import (
	"io"
	"log/slog"
	"os"
	"strings"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
)

// Environment variables of the log, read by every command.
const (
	EnvLogFormat = "OL_LOG_FORMAT" // log format: text or json; instance.json logFormat
	EnvLogLevel  = "OL_LOG_LEVEL"  // lowest log level: debug, info, warn or error; instance.json logLevel
)

// Conflict is an OL_ variable that differs from the value of the same
// setting in instance.json; the variable wins.
type Conflict struct {
	Env       string // the OL_ variable
	EnvValue  string
	Key       string // the instance.json field
	FileValue string
	Value     string // the effective value
	Source    string // where Value comes from
}

// LogConflicts logs each of s.Conflicts as a warning.
func (s Settings) LogConflicts(l *slog.Logger) {
	for _, c := range s.Conflicts {
		l.Warn("OL_ variable and instance.json differ",
			slog.String("env", c.Env), slog.String("env_value", c.EnvValue),
			slog.String("key", c.Key), slog.String("file_value", c.FileValue),
			slog.String("using", c.Value), slog.String("from", c.Source))
	}
}

// Ignored is a configured value that is not used.
type Ignored struct {
	Source string // the OL_ variable or "instance.json <field>"
	Value  string // shortened, without user information
	Reason string // what is accepted
}

// LogIgnored warns about every value that was left out.
func (s Settings) LogIgnored(l *slog.Logger) {
	for _, i := range s.Ignored {
		l.Warn("user-agent contact ignored",
			slog.String("from", i.Source), slog.String("value", i.Value),
			slog.String("reason", i.Reason))
	}
}

// maxExcerpt is how much of a refused value the log repeats, in characters.
const maxExcerpt = 40

// excerpt is the beginning of value for the log, with the user information
// of a URL (which may be a password or token) masked.
func excerpt(value string) string {
	if scheme, rest, ok := strings.Cut(value, "://"); ok {
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		if at := strings.LastIndex(rest[:end], "@"); at >= 0 {
			value = scheme + "://xxxxx" + rest[at:]
		}
	}
	if r := []rune(value); len(r) > maxExcerpt {
		return string(r[:maxExcerpt]) + "…"
	}
	return value
}

// Logger returns the logger of the resolved format and level, writing to w.
func (s Settings) Logger(w io.Writer) *slog.Logger {
	return logging.New(w, s.LogFormat.Value, s.LogLevel.Value)
}

// EarlyLogger is the logger of a command before instance.json is read:
// format and level come from the flags and the OL_ variables only, an
// invalid value is left for Resolve to report.
func EarlyLogger(w io.Writer, f Flags) *slog.Logger {
	pick := func(flag *string, env, def string, parse func(string) (string, error)) string {
		raw := os.Getenv(env)
		if flag != nil {
			raw = *flag
		}
		if v, err := parse(raw); err == nil {
			return v
		}
		return def
	}
	return logging.New(w,
		pick(f.LogFormat, EnvLogFormat, logging.DefaultFormat, logging.ParseFormat),
		pick(f.LogLevel, EnvLogLevel, logging.DefaultLevel, logging.ParseLevel))
}

// resolveLog resolves the format and the level of the log.
func resolveLog(r *resolver, c instance.Config, f Flags) (format, level Setting[string]) {
	checked := func(raw *string, name string, parse func(string) (string, error)) *string {
		if raw == nil {
			return nil
		}
		v, err := parse(*raw)
		if err != nil {
			r.fail(name, *raw, err)
			return nil
		}
		return &v
	}
	set := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	format = resolve(r, layers[string]{
		flagName: "log-format", flag: checked(f.LogFormat, "-log-format", logging.ParseFormat),
		env: EnvLogFormat, parse: logging.ParseFormat,
		key: "logFormat", file: checked(set(c.LogFormat), "instance.json logFormat", logging.ParseFormat),
		def: Setting[string]{Value: logging.DefaultFormat, Source: "default"},
	})
	level = resolve(r, layers[string]{
		flagName: "log-level", flag: checked(f.LogLevel, "-log-level", logging.ParseLevel),
		env: EnvLogLevel, parse: logging.ParseLevel,
		key: "logLevel", file: checked(set(c.LogLevel), "instance.json logLevel", logging.ParseLevel),
		def: Setting[string]{Value: logging.DefaultLevel, Source: "default"},
	})
	return format, level
}
