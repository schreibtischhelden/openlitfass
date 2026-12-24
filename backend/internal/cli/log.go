package cli

import (
	"flag"
	"io"
	"log/slog"

	"openlitfass/backend/internal/settings"
)

// LogFlags adds -log-format and -log-level to fs. Once fs is parsed, set
// copies the ones given on the command line into f.
func LogFlags(fs *flag.FlagSet) (set func(f *settings.Flags)) {
	format := fs.String("log-format", "", "log format: text or json (default: $OL_LOG_FORMAT, else instance.json logFormat, else text)")
	level := fs.String("log-level", "", "lowest log level: debug, info, warn or error (default: $OL_LOG_LEVEL, else instance.json logLevel, else info)")
	return func(f *settings.Flags) {
		fs.Visit(func(fl *flag.Flag) {
			switch fl.Name {
			case "log-format":
				f.LogFormat = format
			case "log-level":
				f.LogLevel = level
			}
		})
	}
}

// StartLogging returns the logger of the resolved settings, writing to w,
// and makes it the default, also for the log package that net/http writes
// to.
func StartLogging(s settings.Settings, w io.Writer) *slog.Logger {
	logger := s.Logger(w)
	slog.SetDefault(logger)
	return logger
}

// LogSettings logs the effective settings, the values that are ignored and
// the OL_ variables that differ from instance.json, after the command's own first line.
func LogSettings(l *slog.Logger, s settings.Settings) {
	l.Info("settings", slog.String("effective", s.String()))
	s.LogIgnored(l)
	s.LogConflicts(l)
}
