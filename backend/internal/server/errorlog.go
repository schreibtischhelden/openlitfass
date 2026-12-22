package server

import (
	"log"
	"log/slog"
	"net/netip"
	"regexp"
	"strings"

	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
)

// hiddenAddr stands for an address that settings.LogClientIPOff leaves out,
// or one that cannot be truncated.
const hiddenAddr = "<address>"

// addrCandidate finds what may be an IP address in a net/http message, with
// its port if there is one: "[2001:db8::1]:443", "192.0.2.7:51234", a bare
// IPv6 address. Only candidates that parse as addresses are rewritten, so
// times such as "10:00:00" stay as they are.
var addrCandidate = regexp.MustCompile(`\[[0-9A-Fa-f:.]+(?:%[\w.-]+)?\](?::\d+)?|\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b|(?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f]{0,4}(?:\.\d{1,3}){0,3}`)

// serverErrorLog returns the http.Server.ErrorLog for l: net/http writes its
// own lines there ("http: panic serving 192.0.2.7:51234: ...", "http: TLS
// handshake error from ..."), so the addresses in them are rewritten as
// mode (settings.LogClientIP*) says before they reach l, at warn.
func serverErrorLog(l *slog.Logger, mode string) *log.Logger {
	return log.New(errorLogWriter{log: logging.OrDiscard(l), mode: mode}, "", 0)
}

type errorLogWriter struct {
	log  *slog.Logger
	mode string
}

func (w errorLogWriter) Write(p []byte) (int, error) {
	msg := redactAddrs(strings.TrimRight(string(p), "\r\n"), w.mode)
	// not cut like logging.Text: a panic line carries its stack; net/http
	// writes these lines itself and the handlers escape them
	w.log.Warn("http server error", slog.String("detail", msg))
	return len(p), nil
}

// redactAddrs rewrites every IP address in s as clientForLog does for mode:
// kept with settings.LogClientIPFull, the network without the port when
// truncated, hiddenAddr when off.
func redactAddrs(s, mode string) string {
	if mode == settings.LogClientIPFull {
		return s
	}
	return addrCandidate.ReplaceAllStringFunc(s, func(m string) string {
		addr, ok := parseAddrPort(m)
		if !ok {
			return m
		}
		if c := clientForLog(addr, mode); c != "" {
			return c
		}
		return hiddenAddr
	})
}

// parseAddrPort parses m as an address with or without a port.
func parseAddrPort(m string) (netip.Addr, bool) {
	if ap, err := netip.ParseAddrPort(m); err == nil {
		return ap.Addr(), true
	}
	if a, err := netip.ParseAddr(strings.Trim(m, "[]")); err == nil {
		return a, true
	}
	return netip.Addr{}, false
}
