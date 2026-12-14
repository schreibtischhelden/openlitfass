// Command serve runs one openLitfass instance self-contained: it serves the
// site over HTTP and fetches + rebuilds on an interval (see
// internal/app.Server). Default command of the container image:
//
//	docker run -v ./weissens.ee:/instance -p 8080:8080 ghcr.io/schreibtischhelden/openlitfass
//
// Usage:
//
//	serve [-addr :8080] [-interval 6h] [-metrics-addr :9090] [-health-addr 127.0.0.1:8081]
//	      [-web DIR] [-public DIR]
//	      [-static-pages] [-sitemap] [-embed] [INSTANCE_DIR]
//
// Flags fall back to environment variables (see internal/app/env.go):
// $OL_LISTEN_ADDR, $OL_METRICS_ADDR, $OL_HEALTH_ADDR, $OL_WEB_DIR, $OL_PUBLIC_DIR,
// $OL_INSTANCE_DIR. -interval, -static-pages, -sitemap and -embed fall back
// to $OL_FETCH_INTERVAL, $OL_STATIC_PAGES, $OL_SITEMAP_GENERATOR and
// $OL_EMBED, then to instance.json (fetchIntervalMinutes, staticPages,
// sitemap, embed); see
// app.ResolveSettings. $OL_MAX_CONNECTIONS (instance.json maxConnections)
// caps the open connections of the site's port,
// (maxConnectionsPerClient) those of one client address while it is crowded. -interval 0 only serves (data updated elsewhere,
// e.g. CI).
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/instance"
)

func main() {
	addr := flag.String("addr", app.EnvOr(app.EnvListenAddr, ":8080"), "listen address")
	interval := flag.Duration("interval", 0, "fetch interval, 0 = never fetch (default: $OL_FETCH_INTERVAL, else instance.json fetchIntervalMinutes, else 6h)")
	webDir := flag.String("web", app.DefaultWebDir(), "core frontend directory")
	publicDir := flag.String("public", os.Getenv(app.EnvPublicDir), "build directory (default <instance>/.openlitfass-serve)")
	metricsAddr := flag.String("metrics-addr", os.Getenv(app.EnvMetricsAddr), "listen address for /metrics and the detailed /healthz, e.g. :9090 (default: neither is served)")
	healthAddr := flag.String("health-addr", os.Getenv(app.EnvHealthAddr), "listen address for a /healthz outside the connection cap, e.g. 127.0.0.1:8081 (default: only the site's own /healthz)")
	staticPages := flag.Bool("static-pages", false, "static event pages and pre-rendered start page (default: $OL_STATIC_PAGES, else instance.json staticPages)")
	sitemap := flag.Bool("sitemap", false, "sitemap.xml and robots.txt, needs baseUrl (default: $OL_SITEMAP_GENERATOR, else instance.json sitemap)")
	embed := flag.Bool("embed", false, "embed.html for iframes on other websites (default: $OL_EMBED, else instance.json embed)")
	flag.Parse()

	var flags app.Flags
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "interval":
			flags.FetchInterval = interval
		case "static-pages":
			flags.StaticPages = staticPages
		case "sitemap":
			flags.Sitemap = sitemap
		case "embed":
			flags.Embed = embed
		}
	})

	inst, err := instance.Load(instance.Dir(flag.Args()))
	if err != nil {
		log.Fatalf("load instance: %v", err)
	}
	settings := app.ResolveSettings(inst.Config, flags)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	s := &app.Server{
		Instance: inst, WebDir: *webDir, PublicDir: *publicDir, MetricsAddr: *metricsAddr, HealthAddr: *healthAddr,
		Interval: settings.FetchInterval.Value, Options: settings.SiteOptions(), FetchSettings: settings.Fetch(),
		MaxConnections: settings.MaxConnections.Value, MaxConnectionsPerClient: settings.MaxConnectionsPerClient.Value,
		Disable: settings.Disabled(),
	}
	log.Printf("openLitfass %s, instance %q (%s)", app.Version, inst.Config.Name, inst.Dir)
	log.Printf("settings: %s", settings)
	err = s.Run(ctx, *addr)
	stop()
	if err != nil {
		log.Fatal(err)
	}
}
