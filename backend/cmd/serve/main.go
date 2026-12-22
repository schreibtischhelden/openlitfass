// Command serve runs one openLitfass instance self-contained: it serves the
// site over HTTP and fetches + rebuilds on an interval (see
// internal/server.Server). Default command of the container image:
//
//	docker run -v ./weissens.ee:/instance -p 8080:8080 ghcr.io/schreibtischhelden/openlitfass
//
// Usage:
//
//	serve [-version] [-addr :8080] [-interval 6h] [-metrics-addr :9090] [-health-addr 127.0.0.1:8081]
//	      [-web DIR] [-public DIR]
//	      [-static-pages] [-sitemap] [-embed] [-log-client-ip full|truncated|off]
//	      [-log-format text|json] [-log-level LEVEL] [INSTANCE_DIR]
//
// Flags fall back to environment variables (see internal/settings/env.go):
// $OL_LISTEN_ADDR, $OL_METRICS_ADDR, $OL_HEALTH_ADDR, $OL_WEB_DIR, $OL_PUBLIC_DIR,
// $OL_INSTANCE_DIR. -web then falls back to /opt/openlitfass/web if that
// directory exists (else exit 2); -health-addr to 127.0.0.1:8081 unless
// $OL_HEALTH_ADDR is set (empty: no health listener). -interval, -static-pages, -sitemap and -embed fall back
// to $OL_FETCH_INTERVAL, $OL_STATIC_PAGES, $OL_SITEMAP_GENERATOR and
// $OL_EMBED, then to instance.json (fetchIntervalMinutes, staticPages,
// sitemap, embed); see
// settings.Resolve. $OL_MAX_CONNECTIONS (instance.json maxConnections)
// caps the open connections of the site's port,
// (maxConnectionsPerClient) those of one client address while it is crowded. The timeouts and size limits of that port are
// settings too (OL_HEADER_TIMEOUT, OL_BODY_TIMEOUT, OL_IDLE_TIMEOUT, OL_STALL_TIMEOUT,
// OL_CROWDED_STALL_TIMEOUT, OL_MIN_RATE_GRACE, OL_MIN_RATE, OL_MAX_HEADER_BYTES) and
// OL_LOG_CLIENT_IP says how client addresses are logged. -log-format and -log-level
// (OL_LOG_FORMAT, OL_LOG_LEVEL, instance.json logFormat and logLevel) set the
// format and the lowest level of the log on stderr. -interval 0 only serves (data updated elsewhere,
// e.g. CI).
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata" // the IANA zone database, for minimal images without tzdata

	"openlitfass/backend/internal/cli"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/server"
	"openlitfass/backend/internal/settings"
)

//nolint:funlen // existing code over the size and complexity limits, reduced on its next change (#238)
func main() {
	addr := flag.String("addr", settings.EnvOr(settings.EnvListenAddr, ":8080"), "listen address")
	interval := flag.Duration("interval", 0, "fetch interval, 0 = never fetch (default: $OL_FETCH_INTERVAL, else instance.json fetchIntervalMinutes, else 6h)")
	webDir := flag.String("web", "", "core frontend directory (default: $OL_WEB_DIR, else /opt/openlitfass/web if it exists)")
	publicDir := flag.String("public", os.Getenv(settings.EnvPublicDir), "build directory (default <instance>/.openlitfass-serve)")
	metricsAddr := flag.String("metrics-addr", os.Getenv(settings.EnvMetricsAddr), "listen address for /metrics and the detailed /healthz, e.g. :9090 (default: neither is served)")
	healthAddr := flag.String("health-addr", "", "listen address for a /healthz outside the connection cap (default: $OL_HEALTH_ADDR if set, else 127.0.0.1:8081; empty: only the site's own /healthz)")
	staticPages := flag.Bool("static-pages", false, "static event pages and pre-rendered start page (default: $OL_STATIC_PAGES, else instance.json staticPages)")
	sitemap := flag.Bool("sitemap", false, "sitemap.xml and robots.txt, needs baseUrl (default: $OL_SITEMAP_GENERATOR, else instance.json sitemap)")
	embed := flag.Bool("embed", false, "embed.html for iframes on other websites (default: $OL_EMBED, else instance.json embed)")
	logClientIP := flag.String("log-client-ip", "", "how client addresses appear in the log: full, truncated (IPv4 /24, IPv6 /48) or off (default: $OL_LOG_CLIENT_IP, else instance.json logClientIp, else truncated)")
	setLogFlags := cli.LogFlags(flag.CommandLine)
	if done, code := cli.Parse(flag.CommandLine, "Serves an openLitfass instance and refreshes it on an interval.", "serve [-addr :8080] [-interval 6h] [-metrics-addr ADDR] [-health-addr ADDR] [-web DIR] [-public DIR] [-static-pages] [-sitemap] [-embed] [-log-client-ip MODE] [-log-format FORMAT] [-log-level LEVEL] [INSTANCE_DIR]", os.Args[1:], os.Stdout, os.Stderr); done {
		os.Exit(code)
	}

	var flags settings.Flags
	healthAddrSet := false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "health-addr":
			healthAddrSet = true
		case "interval":
			flags.FetchInterval = interval
		case "static-pages":
			flags.StaticPages = staticPages
		case "sitemap":
			flags.Sitemap = sitemap
		case "embed":
			flags.Embed = embed
		case "log-client-ip":
			flags.LogClientIP = logClientIP
		}
	})
	setLogFlags(&flags)

	webDirResolved, err := settings.ResolveWebDir(*webDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid settings:\n%v\n", err)
		os.Exit(cli.ExitUsage)
	}
	healthAddrResolved := settings.ResolveHealthAddr(*healthAddr, healthAddrSet)

	inst, err := instance.Load(instance.Dir(flag.Args()))
	if err != nil {
		cli.FatalInstance(settings.EarlyLogger(os.Stderr, flags), err)
	}
	resolved, err := settings.Resolve(inst.Config, flags)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid settings:\n%v\n", err)
		os.Exit(cli.ExitUsage)
	}
	logger := cli.StartLogging(resolved, os.Stderr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// Once the first signal arrived, signal handling goes back to the
	// default, so a second one ends the process at once.
	go func() {
		<-ctx.Done()
		stop()
	}()

	s := &server.Server{
		Instance: inst, WebDir: webDirResolved, PublicDir: *publicDir, MetricsAddr: *metricsAddr, HealthAddr: healthAddrResolved,
		Interval: resolved.FetchInterval.Value, Options: resolved.SiteOptions(), FetchSettings: resolved.Fetch(),
		MaxConnections: resolved.MaxConnections.Value, MaxConnectionsPerClient: resolved.MaxConnectionsPerClient.Value,
		Limits: resolved.Serve(), LogClientIP: resolved.LogClientIP.Value,
		Disable: resolved.Disabled(),
		Log:     logger,
	}
	logger.Info("starting", slog.String("version", settings.VersionString()), slog.String("instance", inst.Config.Name), slog.String("dir", inst.Dir))
	cli.LogSettings(logger, resolved)
	err = s.Run(ctx, *addr)
	stop()
	if err != nil {
		logger.Error("serve stopped", logging.Err(err))
		os.Exit(1)
	}
}
