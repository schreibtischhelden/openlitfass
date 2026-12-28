package commands

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"openlitfass/backend/internal/cli"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/server"
	"openlitfass/backend/internal/settings"
)

// Serve is the command serve (see cmd/serve).
func Serve(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	o := addServeFlags(fs)
	setSiteFlags := siteFlags(fs)
	setLogFlags := cli.LogFlags(fs)
	setDaysAhead := daysAheadFlag(fs)
	setDefaultDuration := defaultDurationFlag(fs)
	setShowEstimatedEnd := showEstimatedEndFlag(fs)
	setDurations := durationFlags(fs)
	if done, code := cli.Parse(fs, "Serves an openLitfass instance and refreshes it on an interval.", "serve [-addr :8080] [-interval 6h] [-metrics-addr ADDR] [-health-addr ADDR] [-web DIR] [-public DIR] [-static-pages] [-sitemap] [-embed] [-bundle=false] [-language TAG] [-languages LIST] [-content-language TAG] [-map-tiles URL] [-days-ahead N] [-default-duration MINUTES] [-show-estimated-end] [-duration-step MINUTES] [-duration-extra MINUTES] [-log-client-ip MODE] [-shutdown-delay 10s] [-log-format FORMAT] [-log-level LEVEL] [INSTANCE_DIR]", args, stdout, stderr); done {
		return code
	}
	var flags settings.Flags
	healthAddrSet := o.set(fs, &flags)
	setSiteFlags(&flags)
	setLogFlags(&flags)
	setDaysAhead(&flags)
	setDefaultDuration(&flags)
	setShowEstimatedEnd(&flags)
	setDurations(&flags)

	webDir, err := settings.ResolveWebDir(*o.webDir)
	if err != nil {
		return invalidSettings(stderr, err)
	}
	healthAddr := settings.ResolveHealthAddr(*o.healthAddr, healthAddrSet)
	flags.Addresses = o.addresses(fs, healthAddr)
	l, code, ok := load(fs.Args(), flags, stderr)
	if !ok {
		return code
	}
	inst, resolved, logger := l.inst, l.settings, l.logger

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Once the first signal arrived, signal handling goes back to the
	// default, so a second one ends the process at once.
	go func() {
		<-ctx.Done()
		stop()
	}()

	s := &server.Server{
		Instance: inst, WebDir: webDir, PublicDir: *o.publicDir, MetricsAddr: *o.metricsAddr, HealthAddr: healthAddr,
		Interval: resolved.FetchInterval.Value, Options: resolved.SiteOptions(), FetchSettings: resolved.Fetch(),
		MaxConnections: resolved.MaxConnections.Value, MaxConnectionsPerClient: resolved.MaxConnectionsPerClient.Value,
		Limits: resolved.Serve(), LogClientIP: resolved.LogClientIP.Value,
		Disable:       resolved.Disabled(),
		ShutdownDelay: resolved.ShutdownDelay.Value,
		Log:           logger,
	}
	logger.Info("starting", slog.String("version", settings.VersionString()), slog.String("instance", inst.Config.Name), slog.String("dir", inst.Dir))
	cli.LogSettings(logger, resolved)
	if err := s.Run(ctx, *o.addr); err != nil {
		logger.Error("serve stopped", logging.Err(err))
		return 1
	}
	return cli.ExitOK
}

// serveFlags are the values of the flags that only serve has.
type serveFlags struct {
	addr, webDir, publicDir, metricsAddr, healthAddr, logClientIP *string
	interval, shutdownDelay                                       *time.Duration
}

func addServeFlags(fs *flag.FlagSet) serveFlags {
	return serveFlags{
		addr:          fs.String("addr", settings.EnvOr(settings.EnvListenAddr, ":8080"), "listen address"),
		interval:      fs.Duration("interval", 0, "fetch interval, 0 = never fetch (default: $OL_FETCH_INTERVAL, else instance.json fetchIntervalMinutes, else 6h)"),
		webDir:        fs.String("web", "", "core frontend directory (default: $OL_WEB_DIR, else /opt/openlitfass/web if it exists)"),
		publicDir:     fs.String("public", os.Getenv(settings.EnvPublicDir), "build directory (default <instance>/.openlitfass-serve)"),
		metricsAddr:   fs.String("metrics-addr", os.Getenv(settings.EnvMetricsAddr), "listen address for /metrics and the detailed /healthz, e.g. :9090 (default: neither is served)"),
		healthAddr:    fs.String("health-addr", "", "listen address for a /healthz outside the connection cap (default: $OL_HEALTH_ADDR if set, else 127.0.0.1:8081; empty: only the site's own /healthz)"),
		logClientIP:   fs.String("log-client-ip", "", "how client addresses appear in the log: full, truncated (IPv4 /24, IPv6 /48) or off (default: $OL_LOG_CLIENT_IP, else instance.json logClientIp, else truncated)"),
		shutdownDelay: fs.Duration("shutdown-delay", 0, "time the site still serves after a stop signal while /healthz answers 503, at most 1m (default: $OL_SHUTDOWN_DELAY, else instance.json shutdownDelaySeconds, else 0)"),
	}
}

// addresses are the listen addresses to check, each with the flag or
// variable it comes from.
func (o serveFlags) addresses(fs *flag.FlagSet, healthAddr string) []settings.Address {
	given := map[string]bool{}
	fs.Visit(func(fl *flag.Flag) { given[fl.Name] = true })
	source := func(name, env string) string {
		if given[name] {
			return "-" + name
		}
		return env
	}
	return []settings.Address{
		{Source: source("addr", settings.EnvListenAddr), Value: *o.addr},
		{Source: source("metrics-addr", settings.EnvMetricsAddr), Value: *o.metricsAddr, Optional: true},
		{Source: source("health-addr", settings.EnvHealthAddr), Value: healthAddr, Optional: true},
	}
}

// set copies the flags given on the command line that override a setting
// into f and reports whether -health-addr was given.
func (o serveFlags) set(fs *flag.FlagSet, f *settings.Flags) (healthAddrSet bool) {
	fs.Visit(func(fl *flag.Flag) {
		switch fl.Name {
		case "health-addr":
			healthAddrSet = true
		case "interval":
			f.FetchInterval = o.interval
		case "log-client-ip":
			f.LogClientIP = o.logClientIP
		case "shutdown-delay":
			f.ShutdownDelay = o.shutdownDelay
		}
	})
	return healthAddrSet
}
