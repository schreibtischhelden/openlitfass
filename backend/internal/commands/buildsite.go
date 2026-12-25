package commands

import (
	"context"
	"flag"
	"io"
	"time"

	"openlitfass/backend/internal/cli"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
)

// BuildSite is the command build-site (see cmd/build-site).
func BuildSite(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("build-site", flag.ContinueOnError)
	webDir := fs.String("web", "", "core frontend directory (default: $OL_WEB_DIR, else /opt/openlitfass/web if it exists)")
	outDir := fs.String("out", "", "output directory (default <instance>/public)")
	setSiteFlags := siteFlags(fs)
	setLogFlags := cli.LogFlags(fs)
	if done, code := cli.Parse(fs, "Assembles the static site of an openLitfass instance.", "build-site [-web DIR] [-out DIR] [-static-pages] [-sitemap] [-embed] [-bundle=false] [-language TAG] [-languages LIST] [-content-language TAG] [-map-tiles URL] [-log-format FORMAT] [-log-level LEVEL] [INSTANCE_DIR]", args, stdout, stderr); done {
		return code
	}
	var flags settings.Flags
	setSiteFlags(&flags)
	setLogFlags(&flags)

	webDirResolved, err := settings.ResolveWebDir(*webDir)
	if err != nil {
		return invalidSettings(stderr, err)
	}
	l, code, ok := load(fs.Args(), flags, stderr)
	if !ok {
		return code
	}
	cli.LogSettings(l.logger, l.settings)
	out := *outDir
	if out == "" {
		out = l.inst.Path("public")
	}
	if err := site.Build(context.Background(), l.inst, webDirResolved, out, l.settings.SiteOptions(), time.Now, l.logger); err != nil {
		l.logger.Error("site not built", logging.Err(err))
		return 1
	}
	return cli.ExitOK
}

// siteFlags adds the flags for the optional parts of the site, shared by
// build-site and serve, to fs. Once fs is parsed, set copies the ones given
// on the command line into f.
func siteFlags(fs *flag.FlagSet) (set func(f *settings.Flags)) {
	staticPages := fs.Bool("static-pages", false, "static event pages and pre-rendered start page (default: $OL_STATIC_PAGES, else instance.json staticPages)")
	sitemap := fs.Bool("sitemap", false, "sitemap.xml and robots.txt, needs baseUrl (default: $OL_SITEMAP_GENERATOR, else instance.json sitemap)")
	embed := fs.Bool("embed", false, "embed.html for iframes on other websites (default: $OL_EMBED, else instance.json embed)")
	bundle := fs.Bool("bundle", true, "bundled and minified scripts; -bundle=false for working on the front end (default: $OL_BUNDLE, else true)")
	language := fs.String("language", "", "default interface language (default: $OL_LANGUAGE, else instance.json language, else en)")
	languages := fs.String("languages", "", "further interface languages, comma-separated (default: $OL_LANGUAGES, else instance.json languages)")
	contentLanguage := fs.String("content-language", "", "language of the content whose source names none (default: $OL_CONTENT_LANGUAGE, else instance.json contentLanguage, else the default interface language)")
	mapTiles := fs.String("map-tiles", "", "address of the map tiles with {z}, {x} and {y}, an https URL or a path within the site (default: $OL_MAP_TILES, else instance.json mapTiles, else the servers of OpenStreetMap)")
	return func(f *settings.Flags) {
		fs.Visit(func(fl *flag.Flag) {
			switch fl.Name {
			case "static-pages":
				f.StaticPages = staticPages
			case "sitemap":
				f.Sitemap = sitemap
			case "embed":
				f.Embed = embed
			case "bundle":
				f.Bundle = bundle
			case "language":
				f.Language = language
			case "languages":
				f.Languages = languages
			case "content-language":
				f.ContentLanguage = contentLanguage
			case "map-tiles":
				f.MapTiles = mapTiles
			}
		})
	}
}
