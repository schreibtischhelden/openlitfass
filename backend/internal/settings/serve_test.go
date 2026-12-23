package settings

import (
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
)

func TestServeDefaultsAreUnchanged(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)

	// Act
	s := mustResolve(t, instance.Config{}, Flags{})

	// Assert
	want := ServeLimits{
		HeaderTimeout: 10 * time.Second, BodyTimeout: 10 * time.Second, IdleTimeout: 3 * time.Minute,
		StallTimeout: 30 * time.Second, CrowdedStallTimeout: 5 * time.Second, MinRateGrace: time.Minute,
		MinRate: 8 << 10, MaxHeaderBytes: 64 << 10,
	}
	if got := s.Serve(); got != want {
		t.Errorf("Serve() = %+v, want %+v", got, want)
	}
	if s.LogClientIP.Value != LogClientIPTruncated || s.LogClientIP.Source != "default" {
		t.Errorf("LogClientIP = %+v, want truncated by default", s.LogClientIP)
	}
}

func TestServeLimitsResolveFromEveryLayer(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	t.Setenv(EnvHeaderTimeout, "20s")
	t.Setenv(EnvMinRate, "500")
	cfg := instance.Config{
		HeaderTimeoutSeconds: ptr(15), BodyTimeoutSeconds: ptr(11), IdleTimeoutSeconds: ptr(120),
		StallTimeoutSeconds: ptr(40), CrowdedStallTimeoutSeconds: ptr(4), MinRateGraceSeconds: ptr(90),
		MinRateBytesPerSecond: ptr(1000), MaxHeaderBytes: ptr(4096),
	}

	// Act
	s := mustResolve(t, cfg, Flags{})

	// Assert: the variable beats the file, the file beats the default.
	want := ServeLimits{
		HeaderTimeout: 20 * time.Second, BodyTimeout: 11 * time.Second, IdleTimeout: 2 * time.Minute,
		StallTimeout: 40 * time.Second, CrowdedStallTimeout: 4 * time.Second, MinRateGrace: 90 * time.Second,
		MinRate: 500, MaxHeaderBytes: 4096,
	}
	if got := s.Serve(); got != want {
		t.Errorf("Serve() = %+v, want %+v", got, want)
	}
	if s.HeaderTimeout.Source != EnvHeaderTimeout || s.BodyTimeout.Source != "instance.json bodyTimeoutSeconds" {
		t.Errorf("sources = %q, %q", s.HeaderTimeout.Source, s.BodyTimeout.Source)
	}
	if logs := conflictLog(s); !strings.Contains(logs, "env=OL_HEADER_TIMEOUT env_value=20s key=headerTimeoutSeconds file_value=15s") {
		t.Errorf("no warning about the differing layers:\n%s", logs)
	}
	str := s.String()
	for _, w := range []string{"header timeout 20s (OL_HEADER_TIMEOUT)", "minimum rate 500 B/s (OL_MIN_RATE)", "header limit 4096 B (instance.json maxHeaderBytes)", "client address in log truncated (default)"} {
		if !strings.Contains(str, w) {
			t.Errorf("String() = %s\nmissing %q", str, w)
		}
	}
}

func TestLogClientIPPrecedence(t *testing.T) {
	tests := []struct {
		name       string
		flag       *string
		env        string
		file       string
		want       string
		wantSource string
	}{
		{"default", nil, "", "", LogClientIPTruncated, "default"},
		{"file", nil, "", "off", LogClientIPOff, "instance.json logClientIp"},
		{"env beats file", nil, "full", "off", LogClientIPFull, EnvLogClientIP},
		{"flag beats env", ptr("off"), "full", "truncated", LogClientIPOff, "-log-client-ip"},
		{"case and blanks are ignored", nil, " Full ", "", LogClientIPFull, EnvLogClientIP},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			if tt.env != "" {
				t.Setenv(EnvLogClientIP, tt.env)
			}

			// Act
			s := mustResolve(t, instance.Config{LogClientIP: tt.file}, Flags{LogClientIP: tt.flag})

			// Assert
			if s.LogClientIP.Value != tt.want || s.LogClientIP.Source != tt.wantSource {
				t.Errorf("LogClientIP = %+v, want %q from %q", s.LogClientIP, tt.want, tt.wantSource)
			}
		})
	}
}

func TestServeSettingsRejectInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		env   map[string]string
		cfg   instance.Config
		flags Flags
		want  string
	}{
		{"timeout zero", map[string]string{EnvHeaderTimeout: "0"}, instance.Config{}, Flags{}, `OL_HEADER_TIMEOUT: invalid value "0"`},
		{"timeout negative", map[string]string{EnvBodyTimeout: "-5s"}, instance.Config{}, Flags{}, `OL_BODY_TIMEOUT: invalid value "-5s"`},
		{"timeout absurd", map[string]string{EnvIdleTimeout: "9999h"}, instance.Config{}, Flags{}, `OL_IDLE_TIMEOUT: invalid value "9999h"`},
		{"timeout not a duration", map[string]string{EnvStallTimeout: "fast"}, instance.Config{}, Flags{}, `OL_STALL_TIMEOUT: invalid value "fast"`},
		{"crowded stall", map[string]string{EnvCrowdedStallTimeout: "0s"}, instance.Config{}, Flags{}, `OL_CROWDED_STALL_TIMEOUT: invalid value "0s"`},
		{"grace", map[string]string{EnvMinRateGrace: "-1m"}, instance.Config{}, Flags{}, `OL_MIN_RATE_GRACE: invalid value "-1m"`},
		{"min rate zero", map[string]string{EnvMinRate: "0"}, instance.Config{}, Flags{}, `OL_MIN_RATE: invalid value "0"`},
		{"min rate absurd", map[string]string{EnvMinRate: "99999999999"}, instance.Config{}, Flags{}, `OL_MIN_RATE: invalid value "99999999999"`},
		{"header bytes too small", map[string]string{EnvMaxHeaderBytes: "10"}, instance.Config{}, Flags{}, `OL_MAX_HEADER_BYTES: invalid value "10"`},
		{"header bytes too large", map[string]string{EnvMaxHeaderBytes: "999999999"}, instance.Config{}, Flags{}, `OL_MAX_HEADER_BYTES: invalid value "999999999"`},
		{"log client ip", map[string]string{EnvLogClientIP: "some"}, instance.Config{}, Flags{}, `OL_LOG_CLIENT_IP: invalid value "some" (want full, truncated or off)`},
		{"file timeout zero", nil, instance.Config{HeaderTimeoutSeconds: ptr(0)}, Flags{}, `instance.json headerTimeoutSeconds: invalid value "0"`},
		{"file timeout absurd", nil, instance.Config{IdleTimeoutSeconds: ptr(1 << 40)}, Flags{}, `instance.json idleTimeoutSeconds: invalid value "1099511627776"`},
		{"file body", nil, instance.Config{BodyTimeoutSeconds: ptr(-1)}, Flags{}, `instance.json bodyTimeoutSeconds: invalid value "-1"`},
		{"file stall", nil, instance.Config{StallTimeoutSeconds: ptr(0)}, Flags{}, `instance.json stallTimeoutSeconds`},
		{"file crowded stall", nil, instance.Config{CrowdedStallTimeoutSeconds: ptr(0)}, Flags{}, `instance.json crowdedStallTimeoutSeconds`},
		{"file grace", nil, instance.Config{MinRateGraceSeconds: ptr(-3)}, Flags{}, `instance.json minRateGraceSeconds`},
		{"file min rate", nil, instance.Config{MinRateBytesPerSecond: ptr(0)}, Flags{}, `instance.json minRateBytesPerSecond: invalid value "0"`},
		{"file header bytes", nil, instance.Config{MaxHeaderBytes: ptr(5)}, Flags{}, `instance.json maxHeaderBytes: invalid value "5"`},
		{"file log client ip", nil, instance.Config{LogClientIP: "all"}, Flags{}, `instance.json logClientIp: invalid value "all"`},
		{"flag log client ip", nil, instance.Config{}, Flags{LogClientIP: ptr("none")}, `-log-client-ip: invalid value "none"`},
		{"shutdown delay negative", map[string]string{EnvShutdownDelay: "-1s"}, instance.Config{}, Flags{}, `OL_SHUTDOWN_DELAY: invalid value "-1s"`},
		{"shutdown delay too long", map[string]string{EnvShutdownDelay: "61s"}, instance.Config{}, Flags{}, `OL_SHUTDOWN_DELAY: invalid value "61s"`},
		{"shutdown delay without a unit", map[string]string{EnvShutdownDelay: "10"}, instance.Config{}, Flags{}, `OL_SHUTDOWN_DELAY: invalid value "10"`},
		{"file shutdown delay negative", nil, instance.Config{ShutdownDelaySeconds: ptr(-1)}, Flags{}, `instance.json shutdownDelaySeconds: invalid value "-1"`},
		{"file shutdown delay too long", nil, instance.Config{ShutdownDelaySeconds: ptr(61)}, Flags{}, `instance.json shutdownDelaySeconds: invalid value "61"`},
		{"flag shutdown delay", nil, instance.Config{}, Flags{ShutdownDelay: ptr(2 * time.Minute)}, `-shutdown-delay: invalid value "2m0s"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			// Act
			_, err := Resolve(tt.cfg, tt.flags)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestServeSettingsAcceptTheBounds(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	cfg := instance.Config{
		HeaderTimeoutSeconds: ptr(1), IdleTimeoutSeconds: ptr(int(maxServeTimeout / time.Second)),
		MinRateBytesPerSecond: ptr(maxMinRate), MaxHeaderBytes: ptr(minMaxHeaderBytes),
	}

	// Act
	s, err := Resolve(cfg, Flags{})

	// Assert
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if s.HeaderTimeout.Value != time.Second || s.IdleTimeout.Value != maxServeTimeout || s.MinRate.Value != maxMinRate || s.MaxHeaderBytes.Value != minMaxHeaderBytes {
		t.Errorf("Serve() = %+v", s.Serve())
	}
}

func TestShutdownDelayResolvesFromEveryLayer(t *testing.T) {
	tests := []struct {
		name       string
		flag       *time.Duration
		env        string
		file       *int
		want       time.Duration
		wantSource string
	}{
		{"off by default", nil, "", nil, 0, "default"},
		{"file", nil, "", ptr(5), 5 * time.Second, "instance.json shutdownDelaySeconds"},
		{"file upper bound", nil, "", ptr(60), time.Minute, "instance.json shutdownDelaySeconds"},
		{"env beats file", nil, "10s", ptr(5), 10 * time.Second, EnvShutdownDelay},
		{"env switches it off", nil, "0", ptr(5), 0, EnvShutdownDelay},
		{"flag beats env", ptr(time.Second), "10s", ptr(5), time.Second, "-shutdown-delay"},
		{"flag upper bound", ptr(time.Minute), "", nil, time.Minute, "-shutdown-delay"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvShutdownDelay, tt.env)

			// Act
			s := mustResolve(t, instance.Config{ShutdownDelaySeconds: tt.file}, Flags{ShutdownDelay: tt.flag})

			// Assert
			if s.ShutdownDelay.Value != tt.want || s.ShutdownDelay.Source != tt.wantSource {
				t.Errorf("ShutdownDelay = %+v, want %s from %q", s.ShutdownDelay, tt.want, tt.wantSource)
			}
		})
	}
}
