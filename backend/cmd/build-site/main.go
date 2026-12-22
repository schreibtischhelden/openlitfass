// Command build-site assembles the deployable static site for an instance
// (see internal/site.Build).
//
// Usage:
//
//	build-site [-version] [-web DIR] [-out DIR] [-static-pages] [-sitemap] [-embed]
//	           [-log-format text|json] [-log-level LEVEL] [INSTANCE_DIR]
//
// -web falls back to $OL_WEB_DIR (else /opt/openlitfass/web, where the
// container image puts it, if that directory exists; otherwise the command
// exits with status 2), INSTANCE_DIR to $OL_INSTANCE_DIR. -static-pages,
// -sitemap and -embed fall back to $OL_STATIC_PAGES, $OL_SITEMAP_GENERATOR
// and $OL_EMBED, then to instance.json staticPages, sitemap and embed (all
// off by default; see settings.Resolve). -out defaults to <instance>/public.
// -log-format and -log-level fall back to $OL_LOG_FORMAT and $OL_LOG_LEVEL,
// then to instance.json logFormat and logLevel (default text, info).
package main

import (
	"flag"
	"fmt"
	"os"
	"time"
	_ "time/tzdata" // the IANA zone database, for minimal images without tzdata

	"openlitfass/backend/internal/cli"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
)

func main() {
	webDir := flag.String("web", "", "core frontend directory (default: $OL_WEB_DIR, else /opt/openlitfass/web if it exists)")
	outDir := flag.String("out", "", "output directory (default <instance>/public)")
	staticPages := flag.Bool("static-pages", false, "static event pages and pre-rendered start page (default: $OL_STATIC_PAGES, else instance.json staticPages)")
	sitemap := flag.Bool("sitemap", false, "sitemap.xml and robots.txt, needs baseUrl (default: $OL_SITEMAP_GENERATOR, else instance.json sitemap)")
	embed := flag.Bool("embed", false, "embed.html for iframes on other websites (default: $OL_EMBED, else instance.json embed)")
	setLogFlags := cli.LogFlags(flag.CommandLine)
	if done, code := cli.Parse(flag.CommandLine, "Assembles the static site of an openLitfass instance.", "build-site [-web DIR] [-out DIR] [-static-pages] [-sitemap] [-embed] [-log-format FORMAT] [-log-level LEVEL] [INSTANCE_DIR]", os.Args[1:], os.Stdout, os.Stderr); done {
		os.Exit(code)
	}

	var flags settings.Flags
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "static-pages":
			flags.StaticPages = staticPages
		case "sitemap":
			flags.Sitemap = sitemap
		case "embed":
			flags.Embed = embed
		}
	})
	setLogFlags(&flags)

	webDirResolved, err := settings.ResolveWebDir(*webDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid settings:\n%v\n", err)
		os.Exit(cli.ExitUsage)
	}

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
	cli.LogSettings(logger, resolved)
	out := *outDir
	if out == "" {
		out = inst.Path("public")
	}
	if err := site.Build(inst, webDirResolved, out, resolved.SiteOptions(), time.Now, logger); err != nil {
		logger.Error("site not built", logging.Err(err))
		os.Exit(1)
	}
}
