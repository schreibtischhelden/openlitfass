// Command build-site assembles the deployable static site for an instance
// (see internal/site.Build).
//
// Usage:
//
//	build-site [-version] [-web DIR] [-out DIR] [-static-pages] [-sitemap] [-embed] [-bundle=false]
//	           [-language TAG] [-languages LIST] [-content-language TAG] [-map-tiles URL]
//	           [-log-format text|json] [-log-level LEVEL] [INSTANCE_DIR]
//
// -web falls back to $OL_WEB_DIR (else /opt/openlitfass/web, where the
// container image puts it, if that directory exists; otherwise the command
// exits with status 2), INSTANCE_DIR to $OL_INSTANCE_DIR. -static-pages,
// -sitemap and -embed fall back to $OL_STATIC_PAGES, $OL_SITEMAP_GENERATOR
// and $OL_EMBED, then to instance.json staticPages, sitemap and embed (all
// off by default; see settings.Resolve). -language and -languages fall back
// to $OL_LANGUAGE and $OL_LANGUAGES, then to instance.json language and
// languages (default en, none). -out defaults to <instance>/public.
// -log-format and -log-level fall back to $OL_LOG_FORMAT and $OL_LOG_LEVEL,
// then to instance.json logFormat and logLevel (default text, info).
package main

import (
	"os"

	"openlitfass/backend/internal/commands"
)

func main() {
	os.Exit(commands.BuildSite(os.Args[1:], os.Stdout, os.Stderr))
}
