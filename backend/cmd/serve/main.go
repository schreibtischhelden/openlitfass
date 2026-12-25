// Command serve runs one openLitfass instance self-contained: it serves the
// site over HTTP and fetches + rebuilds on an interval (see
// internal/server.Server). Default command of the container image:
//
//	docker run -v ./my-instance:/instance -p 8080:8080 ghcr.io/schreibtischhelden/openlitfass
//
// Usage:
//
//	serve [-version] [-addr :8080] [-interval 6h] [-metrics-addr :9090] [-health-addr 127.0.0.1:8081]
//	      [-web DIR] [-public DIR]
//	      [-static-pages] [-sitemap] [-embed] [-bundle=false] [-log-client-ip full|truncated|off]
//	      [-language TAG] [-languages LIST] [-content-language TAG] [-map-tiles URL]
//	      [-shutdown-delay 10s]
//	      [-log-format text|json] [-log-level LEVEL] [INSTANCE_DIR]
//
// Flags fall back to environment variables (see internal/settings/env.go):
// $OL_LISTEN_ADDR, $OL_METRICS_ADDR, $OL_HEALTH_ADDR, $OL_WEB_DIR, $OL_PUBLIC_DIR,
// $OL_INSTANCE_DIR. -web then falls back to /opt/openlitfass/web if that
// directory exists (else exit 2); -health-addr to 127.0.0.1:8081 unless
// $OL_HEALTH_ADDR is set (empty: no health listener). -interval, -static-pages, -sitemap and -embed fall back
// to $OL_FETCH_INTERVAL, $OL_STATIC_PAGES, $OL_SITEMAP_GENERATOR and
// $OL_EMBED, then to instance.json (fetchIntervalMinutes, staticPages,
// sitemap, embed); -language and -languages to $OL_LANGUAGE and
// $OL_LANGUAGES, then to instance.json language (default en) and languages; see
// settings.Resolve. $OL_MAX_CONNECTIONS (instance.json maxConnections)
// caps the open connections of the site's port,
// (maxConnectionsPerClient) those of one client address while it is crowded. The timeouts and size limits of that port are
// settings too (OL_HEADER_TIMEOUT, OL_BODY_TIMEOUT, OL_IDLE_TIMEOUT, OL_STALL_TIMEOUT,
// OL_CROWDED_STALL_TIMEOUT, OL_MIN_RATE_GRACE, OL_MIN_RATE, OL_MAX_HEADER_BYTES) and
// OL_LOG_CLIENT_IP says how client addresses are logged. -log-format and
// -log-level (OL_LOG_FORMAT, OL_LOG_LEVEL, instance.json logFormat and
// logLevel) set the format and the lowest level of the log on stderr.
// -interval 0 only serves (data updated elsewhere, e.g. CI).
//
// The ports open before the first build: until it is online, the site and
// /healthz answer 503 and /livez answers 200. On SIGTERM or SIGINT /healthz
// answers 503, a running build or fetch is cancelled, the site keeps serving
// for -shutdown-delay (OL_SHUTDOWN_DELAY, instance.json shutdownDelaySeconds;
// default 0; not while there is no build to serve), then open requests
// finish. A second signal ends the process at once.
//
// Exit status: 0 after a signal, also if it interrupted a build or a fetch
// (nothing unfinished is served, and the next start begins anew); 1 if serve
// cannot run, or if open requests or background tasks do not end within 8 s;
// 2 for invalid flags or settings.
package main

import (
	"os"

	"openlitfass/backend/internal/commands"
)

func main() {
	os.Exit(commands.Serve(os.Args[1:], os.Stdout, os.Stderr))
}
