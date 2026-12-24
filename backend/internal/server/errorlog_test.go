package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
)

func TestRedactAddrs(t *testing.T) {
	const (
		v4 = "http: panic serving 192.0.2.77:51234: boom at 10:00:00"
		v6 = "http: TLS handshake error from [2001:db8:abcd:12::7]:443: EOF"
	)
	for _, tt := range []struct {
		mode, in, want string
	}{
		{settings.LogClientIPFull, v4, v4},
		{settings.LogClientIPFull, v6, v6},
		{settings.LogClientIPTruncated, v4, "http: panic serving 192.0.2.0/24: boom at 10:00:00"},
		{settings.LogClientIPTruncated, v6, "http: TLS handshake error from 2001:db8:abcd::/48: EOF"},
		{"", v4, "http: panic serving 192.0.2.0/24: boom at 10:00:00"},
		{settings.LogClientIPOff, v4, "http: panic serving <address>: boom at 10:00:00"},
		{settings.LogClientIPOff, v6, "http: TLS handshake error from <address>: EOF"},
		{settings.LogClientIPOff, "accept tcp [::]:8080: too many open files; client ::ffff:192.0.2.9 and 2001:db8::5", "accept tcp <address>: too many open files; client <address> and <address>"},
		{settings.LogClientIPTruncated, "version 1.2.3 took 300.5ms", "version 1.2.3 took 300.5ms"},
	} {
		t.Run(tt.mode+"/"+tt.in, func(t *testing.T) {
			// Act
			got := redactAddrs(tt.in, tt.mode)

			// Assert
			if got != tt.want {
				t.Errorf("redactAddrs(%q, %q) = %q, want %q", tt.in, tt.mode, got, tt.want)
			}
		})
	}
}

func TestServerErrorLogFollowsLogClientIP(t *testing.T) {
	for _, tt := range []struct {
		mode     string
		want     string
		wantFull bool
	}{
		{settings.LogClientIPFull, "127.0.0.1:", true},
		{settings.LogClientIPTruncated, "127.0.0.0/24", false},
		{settings.LogClientIPOff, "<address>", false},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			// Arrange: a handler that panics makes net/http log the client
			var buf bytes.Buffer
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
			srv.Config.ErrorLog = serverErrorLog(logging.New(&buf, logging.FormatText, logging.LevelInfo), tt.mode)
			srv.Start()
			defer srv.Close()

			// Act
			if resp, err := srv.Client().Get(srv.URL); err == nil {
				_ = resp.Body.Close()
			}
			srv.Close()

			// Assert
			got := buf.String()
			if !strings.Contains(got, `level=WARN msg="http server error" detail="http: panic serving `+tt.want) {
				t.Errorf("log = %q, want the client as %q", got, tt.want)
			}
			if full := strings.Contains(got, "127.0.0.1:"); full != tt.wantFull {
				t.Errorf("log = %q, full address shown: %t, want %t", got, full, tt.wantFull)
			}
		})
	}
}
