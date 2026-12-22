// Package logging builds the structured logger of the commands (log/slog)
// and holds the helpers the packages log with: the commands create one
// logger in main (New) and pass it on; a package that receives none logs
// nothing (OrDiscard).
package logging

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"unicode/utf8"
)

// Log formats (OL_LOG_FORMAT, instance.json logFormat).
const (
	FormatText = "text"
	FormatJSON = "json"
)

// Log levels (OL_LOG_LEVEL, instance.json logLevel).
const (
	LevelDebug = "debug"
	LevelInfo  = "info"
	LevelWarn  = "warn"
	LevelError = "error"
)

// Defaults of format and level.
const (
	DefaultFormat = FormatText
	DefaultLevel  = LevelInfo
)

// MaxTextLen is the length in bytes at which Text and Err cut text from
// outside (remote servers, source files) before it goes into the log.
const MaxTextLen = 500

// ParseFormat checks a log format: text or json, case ignored.
func ParseFormat(s string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case FormatText, FormatJSON:
		return v, nil
	}
	return "", errors.New("want text or json")
}

// ParseLevel checks a log level: debug, info, warn or error, case ignored.
func ParseLevel(s string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case LevelDebug, LevelInfo, LevelWarn, LevelError:
		return v, nil
	}
	return "", errors.New("want debug, info, warn or error")
}

// slogLevel maps a level checked by ParseLevel to its slog.Level; anything
// else is info.
func slogLevel(level string) slog.Level {
	switch level {
	case LevelDebug:
		return slog.LevelDebug
	case LevelWarn:
		return slog.LevelWarn
	case LevelError:
		return slog.LevelError
	}
	return slog.LevelInfo
}

// New returns a logger writing to w in format (FormatText or FormatJSON;
// anything else is text) that drops records below level.
func New(w io.Writer, format, level string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slogLevel(level)}
	if format == FormatJSON {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

// discard drops every record.
var discard = slog.New(slog.DiscardHandler)

// OrDiscard returns l, or a logger that drops every record if l is nil, so
// a package can be used (in tests, by other code) without a logger.
func OrDiscard(l *slog.Logger) *slog.Logger {
	if l == nil {
		return discard
	}
	return l
}

// Text is an attribute for text from outside, cut to MaxTextLen bytes, with
// control characters and line separators replaced by U+FFFD.
func Text(key, s string) slog.Attr {
	return slog.String(key, controlReplacer.Replace(Cut(s)))
}

// Err is the attribute "err" for err, its text cut like Text; nil errors
// give an empty attribute, which the handlers leave out.
func Err(err error) slog.Attr {
	if err == nil {
		return slog.Attr{}
	}
	return slog.String("err", controlReplacer.Replace(Cut(err.Error())))
}

// Cut cuts s to at most MaxTextLen bytes, at a rune boundary, and marks
// the cut with "…".
func Cut(s string) string {
	if len(s) <= MaxTextLen {
		return s
	}
	cut := MaxTextLen
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
