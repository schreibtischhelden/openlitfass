// Command build-site assembles the deployable static site for an instance
// (see internal/app.BuildSite).
//
// Usage:
//
//	build-site [-web DIR] [-out DIR] [-static-pages] [-sitemap] [INSTANCE_DIR]
//
// -web falls back to $OL_WEB_DIR (else /opt/openlitfass/web, where the
// container image puts it), INSTANCE_DIR to $OL_INSTANCE_DIR. -static-pages
// and -sitemap fall back to $OL_STATIC_PAGES and $OL_SITEMAP_GENERATOR, then
// to instance.json staticPages and sitemap (both off by default; see
// app.ResolveSettings). -out defaults to <instance>/public.
package main

import (
	"flag"
	"log"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/instance"
)

func main() {
	webDir := flag.String("web", app.DefaultWebDir(), "core frontend directory")
	outDir := flag.String("out", "", "output directory (default <instance>/public)")
	staticPages := flag.Bool("static-pages", false, "static event pages and pre-rendered start page (default: $OL_STATIC_PAGES, else instance.json staticPages)")
	sitemap := flag.Bool("sitemap", false, "sitemap.xml and robots.txt, needs baseUrl (default: $OL_SITEMAP_GENERATOR, else instance.json sitemap)")
	flag.Parse()

	var flags app.Flags
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "static-pages":
			flags.StaticPages = staticPages
		case "sitemap":
			flags.Sitemap = sitemap
		}
	})

	inst, err := instance.Load(instance.Dir(flag.Args()))
	if err != nil {
		log.Fatalf("load instance: %v", err)
	}
	settings := app.ResolveSettings(inst.Config, flags)
	log.Printf("settings: %s", settings)
	out := *outDir
	if out == "" {
		out = inst.Path("public")
	}
	if err := app.BuildSite(inst, *webDir, out, settings.SiteOptions()); err != nil {
		log.Fatal(err)
	}
}
