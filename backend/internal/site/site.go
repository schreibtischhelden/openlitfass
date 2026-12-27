// Package site assembles the static site of an instance (Build): the
// core front end, the instance's theme and data, and the optional static
// pages, calendar feeds, sitemap and embed page.
package site

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/settings"
)

// BuildMarker marks an output directory created by Build; only such
// directories are ever wiped.
const BuildMarker = ".openlitfass-build"

const marker = BuildMarker

// CustomScriptFile is the optional instance script (<instance>/site/), loaded
// with defer in the head of every generated page, e.g. for visitor statistics.
const CustomScriptFile = "custom-script.js"

// page is what web/index.html gets rendered with.
type page struct {
	instance.Config
	pageLinks
	Logo         template.HTML
	PageTitle    string
	MetaDesc     string
	Canonical    string         // absolute URL of this page, "" without BaseURL
	NoIndex      bool           // shows only what the visitor's device holds
	StaticPages  bool           // OL_STATIC_PAGES: the static pages exist
	TouchIcon    bool           // site/icon-192.png exists (apple-touch-icon)
	CustomScript bool           // site/custom-script.js exists
	Feeds        bool           // calendar feeds exist (data/events.json, see feeds.go)
	Places       bool           // the instance has places.json (data/places.json)
	Commands     []commandWords // words of the commands in the search field, see commands.go
	// What follows is for crawlers and visitors without JavaScript; the app
	// replaces it once it has loaded the data. Start is pre-rendered into the
	// list of events (today's, else the next day with some), nil = none; Months
	// are the static pages of the months, Kinds those of the day, weekend and
	// week of Start, PlaceGroups those of the places.
	Start       *startDay
	Months      []staticMonth
	Kinds       []kindLink // the pages of the start day, its weekend and week
	PlaceGroups []staticPlaceGroup
}

// skipWebFile leaves out what is not part of the site: index.html (rendered
// separately), the templates and the front-end unit tests (*.test.js).
func skipWebFile(rel string) bool {
	return rel == "index.html" || strings.HasPrefix(rel, templatesDir+"/") || strings.HasSuffix(rel, ".test.js")
}

// Build assembles the deployable static site for an instance into out:
//
//  1. the core frontend (webDir, everything except index.html and tests)
//  2. overlaid with <instance>/site/ (theme.css, logo.svg, fonts, ...); the
//     theme of an outdated instance with its custom properties renamed
//  3. plus <instance>/data/*.json (written by Fetch)
//  4. for every interface language a page per view (see addresses.go):
//     webDir/index.html rendered as a Go html/template with the values from
//     instance.json and the instance logo inlined
//  5. optional (SiteOptions): static pages for search engines and visitors
//     without JavaScript (one per event, day, week, weekend, month and place, pre-rendered lists), sitemap.xml
//     and robots.txt (see static.go), embed.html for iframes on other
//     websites (see embed.go)
//  6. calendar feeds and per-event .ics files (feeds/, see feeds.go)
//  7. the error page (404.html, see errorpage.go)
//  8. "/", which leads to a language, and the redirects from other addresses
//     to those in use (see redirects.go)
//  9. data/site.json, manifest.webmanifest, sw.js with an id over the app shell
//
// Unless switched off (SiteOptions.Unbundled), the pages load the front end as
// minified bundles (see bundle.go).
//
// out is wiped first, but only if Build created it (BuildMarker) or it
// is empty/missing. now is the clock of the build (time.Now in production);
// together with inst.Location it decides "today" for the static pages,
// feeds, sitemap and embed.
// l receives the log of the build (nil: nothing is logged).
//
// Once ctx is cancelled, Build stops before the next file and returns an
// error that wraps ctx.Err(). out is then incomplete and must not be served.
//
//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
//revive:disable-next-line:argument-limit accepted: over the argument limit, reduced when next changed
func Build(ctx context.Context, inst instance.Instance, webDir, out string, opts settings.SiteOptions, now func() time.Time, l *slog.Logger) error {
	l = logging.OrDiscard(l)
	clk := model.Clock{Loc: inst.Location, Now: now}.Frozen()
	// inst is a copy: the resolved languages replace those of instance.json
	// for this build.
	if opts.Language != "" {
		inst.Config.Language, inst.Config.Languages = opts.Language, opts.Languages
	}
	if opts.ContentLanguage != "" {
		inst.Config.ContentLanguage = opts.ContentLanguage
	}
	if opts.MapTiles != "" {
		inst.Config.MapTiles = opts.MapTiles
	}
	if inst.Config.Language == "" {
		inst.Config.Language = instance.DefaultLanguage
	}
	content := cmp.Or(inst.Config.ContentLanguage, inst.Config.Language)
	if err := prepareOut(out, inst.Dir, webDir); err != nil {
		return fmt.Errorf("prepare %s: %w", out, err)
	}
	if err := copyTree(ctx, webDir, out, skipWebFile); err != nil {
		return fmt.Errorf("copy core web: %w", err)
	}
	if err := copyTree(ctx, inst.SiteDir(), out, nil); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("copy instance site: %w", err)
	}
	// A missing or unusable outline leaves the maps as they are without one.
	if err := checkBorder(out, inst.Config.MapBorder); err != nil {
		l.Warn("mapBorder: the maps show no border; run the workflow Render map", "error", err)
		inst.Config.MapBorder = 0
	}
	if err := migrateTheme(inst, out); err != nil {
		return err
	}
	if err := copyTree(ctx, inst.DataDir(), filepath.Join(out, "data"), func(rel string) bool {
		return !strings.HasSuffix(rel, "/") && !strings.HasSuffix(rel, ".json") ||
			rel == places.CoordinatesFile // in places.json (writePlaces)
	}); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("copy data: %w", err)
	}
	logo, err := readLogo(webDir, inst)
	if err != nil {
		return err
	}
	langs, err := siteLanguages(webDir, inst.Config.Language, inst.Config.Languages)
	if err != nil {
		return err
	}
	commands, err := commandsOf(webDir, langs[0])
	if err != nil {
		return err
	}
	b := &builder{ctx: ctx, inst: inst, webDir: webDir, out: out, clk: clk, texts: langs[0].texts, logo: logo, l: l, langs: langs, lang: langs[0], content: content, commands: commands, darkTiles: darkTilesOf(out, inst.Config.MapTiles), assets: map[string]string{}}
	var bundles *bundled
	if !opts.Unbundled {
		if bundles, err = b.bundle(opts.Embed); err != nil {
			return err
		}
		b.bundled = bundles != nil
	}
	if err := b.hashAssets(); err != nil {
		return fmt.Errorf("asset names: %w", err)
	}
	if hasInlineStyle(logo) {
		l.Warn("site/logo.svg has inline styles, so the pages allow them (Content-Security-Policy); presentation attributes such as fill=\"…\" avoid that")
	}
	fav, err := makeFavicon(logo, inst.Config.ThemeColor)
	if err != nil {
		return fmt.Errorf("favicon: %w", err)
	}
	if err := os.WriteFile(filepath.Join(out, FaviconFile), fav, 0o644); err != nil {
		return fmt.Errorf("favicon: %w", err)
	}
	// Places (<instance>/places.json, optional): data/places.json for the
	// app, with OL_STATIC_PAGES also their pages.
	pl, err := b.writePlaces()
	if err != nil {
		return fmt.Errorf("places: %w", err)
	}
	if err := assignPlaces(out, pl, nil, l); err != nil {
		return fmt.Errorf("places: %w", err)
	}
	// Before the pages, which name the file only if there is one.
	if err := b.writeTranslations(pl); err != nil {
		return fmt.Errorf("translations: %w", err)
	}
	feeds, err := b.feeds(pl)
	if err != nil {
		return fmt.Errorf("calendar feeds: %w", err)
	}
	furtherFeeds, err := b.languageFeeds(pl)
	if err != nil {
		return fmt.Errorf("calendar feeds: %w", err)
	}
	if err := b.errorPage(); err != nil {
		return err
	}
	var events []staticEvent // in the default language
	for i, lang := range langs {
		lb := b.in(lang)
		if i > 0 {
			lb.l = logging.OrDiscard(nil) // the same as for the default language
		}
		own := feeds
		if idx, ok := furtherFeeds[lang.Code]; ok {
			own, lb.feedsPrefix = idx, lang.Prefix
		}
		found, err := lb.languagePages(pl, own, opts)
		if err != nil {
			return fmt.Errorf("language %s: %w", lang.Code, err)
		}
		if i == 0 {
			events = found
		}
	}
	if opts.Sitemap {
		pages := sitemapPages{hasPlaces: pl != nil}
		if opts.StaticPages {
			pages.events, pages.months = events, b.staticMonths(events)
			if pl != nil {
				for _, p := range pl.Places {
					pages.placeIDs = append(pages.placeIDs, p.ID)
				}
			}
		}
		if err := b.sitemap(pages); err != nil {
			return err
		}
	}
	if err := b.startPages(); err != nil {
		return fmt.Errorf("start page: %w", err)
	}
	if err := b.redirects(); err != nil {
		return fmt.Errorf("redirects: %w", err)
	}
	b.warnBasePath()
	if err := writeJSON(filepath.Join(out, "data", "site.json"), siteJSON{Config: inst.Config, Version: footerVersion(inst.Config), Feeds: feeds}); err != nil {
		return fmt.Errorf("write site.json: %w", err)
	}
	// The last steps write little, but a cancelled build must not pass for a
	// complete one.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := stampServiceWorker(out, langs, bundles, b.assets); err != nil {
		return fmt.Errorf("service worker: %w", err)
	}
	l.Info("site built", slog.String("instance", inst.Config.Name), slog.String("dir", out))
	return nil
}

// warnBasePath names the one case of an instance under a path that serve cannot
// tell apart (server/basepath.go).
func (b *builder) warnBasePath() {
	if root := b.rootPath(); root != "/" && fileExists(filepath.Join(b.out, filepath.FromSlash(root))) {
		b.l.Warn("the path of baseUrl is also a directory of the site: a reverse proxy in front of serve must keep the path", slog.String("path", root))
	}
}

// allStaticPages writes the static pages of the events and places in the
// language of b.
func (b *builder) allStaticPages(events []staticEvent, pl *places.File) error {
	if err := b.staticPages(events); err != nil {
		return fmt.Errorf("static pages: %w", err)
	}
	if pl != nil {
		if err := b.placePages(pl, events); err != nil {
			return fmt.Errorf("place pages: %w", err)
		}
	}
	return nil
}

// languagePages writes the pages of the language of b: the app, its manifest
// and, as far as opts ask for them, the static pages and the embed page. Data
// exists once, for all languages; feeds are those the pages link. It returns the events it needed.
func (b *builder) languagePages(pl *places.File, feeds *feedIndex, opts settings.SiteOptions) ([]staticEvent, error) {
	if err := b.ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(b.dir(), 0o755); err != nil {
		return nil, err
	}
	var events []staticEvent
	if opts.StaticPages || opts.Embed {
		var err error
		if events, err = b.loadStaticEvents(); err != nil {
			return nil, err
		}
		if err := assignPlaces(b.out, pl, events, logging.OrDiscard(nil)); err != nil {
			return nil, fmt.Errorf("places: %w", err)
		}
		withPlaces(events, pl)
	}
	if b.lang.Code != b.langs[0].Code {
		if err := b.errorPage(); err != nil {
			return nil, err
		}
	}
	if err := b.appPages(events, pl, opts); err != nil {
		return nil, fmt.Errorf("render index.html: %w", err)
	}
	if opts.StaticPages {
		if err := b.allStaticPages(events, pl); err != nil {
			return nil, err
		}
	}
	if opts.Embed {
		if err := b.embed(events, feeds); err != nil {
			return nil, fmt.Errorf("embed: %w", err)
		}
	}
	if err := writeJSON(filepath.Join(b.dir(), manifestFile), b.manifest()); err != nil {
		return nil, fmt.Errorf("write manifest: %w", err)
	}
	return events, nil
}

// redirects writes the redirect pages and keeps the scripts for several
// languages out of a site with one.
func (b *builder) redirects() error {
	if len(b.langs) == 1 {
		for _, script := range []string{languageScript, errorScript} {
			if err := os.Remove(filepath.Join(b.out, filepath.FromSlash(script))); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return b.writeRedirects(rewritesOf(b.langs, b.inst.SiteDir()))
}

// prepareOut empties out, but only if it's safe: never the instance or web
// directory themselves, and only a directory that a previous build-site run
// created (or a directory that doesn't exist / is empty yet).
func prepareOut(out, instDir, webDir string) error {
	absOut, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	for _, other := range []string{instDir, webDir} {
		if absOther, err := filepath.Abs(other); err == nil && absOther == absOut {
			return fmt.Errorf("refusing to use %s as output: it is an input directory", out)
		}
	}

	entries, err := os.ReadDir(out)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// nothing to clean
	case err != nil:
		return err
	case len(entries) > 0:
		if _, err := os.Stat(filepath.Join(out, marker)); err != nil {
			return fmt.Errorf("refusing to wipe %s: not empty and not created by build-site (no %s)", out, marker)
		}
		if err := os.RemoveAll(out); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, marker), []byte("generated by build-site, safe to delete\n"), 0o644)
}

// copyTree copies every regular file under src into dst, keeping relative
// paths and overwriting existing files. skip (may be nil) gets the
// slash-separated path relative to src; directories end in "/" and are
// skipped as a whole.
func copyTree(ctx context.Context, src, dst string, skip func(rel string) bool) error {
	if _, err := os.Stat(src); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel != "." && skip != nil && skip(filepath.ToSlash(rel)+"/") {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if skip != nil && skip(filepath.ToSlash(rel)) {
			return nil
		}
		return copyFile(path, filepath.Join(dst, rel))
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close() // the copy error is the one to report
		return err
	}
	return out.Close()
}

// migrateTheme writes the theme of an outdated instance to out with the
// custom properties renamed (instance.Instance.Migrate); the file in the
// instance stays as it is.
func migrateTheme(inst instance.Instance, out string) error {
	if !inst.MigratesTheme() {
		return nil
	}
	theme := filepath.FromSlash(instance.ThemeFile)
	css, err := os.ReadFile(filepath.Join(inst.SiteDir(), theme))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("migrate theme: %w", err)
	}
	if err := os.WriteFile(filepath.Join(out, theme), []byte(inst.MigrateTheme(string(css))), 0o644); err != nil { //nolint:gosec // the theme inside the build directory created by Build
		return fmt.Errorf("migrate theme: %w", err)
	}
	return nil
}

// readLogo returns the instance logo if present, else the core default.
func readLogo(webDir string, inst instance.Instance) (template.HTML, error) {
	// Instance logo if present, else the core's neutral default. Inlined
	// (not <img>) so it can use currentColor and the theme's CSS classes.
	// The file comes from the instance repo itself, so it is trusted.
	logoPath := filepath.Join(inst.SiteDir(), "logo.svg")
	logo, err := os.ReadFile(logoPath)
	if errors.Is(err, fs.ErrNotExist) {
		logo, err = os.ReadFile(filepath.Join(webDir, "logo.svg"))
	}
	if err != nil {
		return "", fmt.Errorf("read logo: %w", err)
	}
	// The logo is the instance's own SVG from its repository, inlined on purpose.
	return template.HTML(logo), nil //nolint:gosec // trusted instance content
}

// viewTitles are the catalogue keys for the names of the views in the title of
// their pages. The events have that of the site.
var viewTitles = map[string]string{
	"weekend":  "period.weekend",
	"period":   "period.label",
	"places":   "place.heading",
	"saved":    "list.savedHeading",
	"about":    "about.label",
	"settings": "settings.label",
}

// hasView reports whether the site has a view: the places need places.json.
func (b *builder) hasView(view string) bool {
	return view != placesDir || fileExists(b.inst.Path(places.FileName))
}

// appPages renders the app, one page per view: the same page with another
// title, so that every view has an address that static hosting can answer.
func (b *builder) appPages(events []staticEvent, pl *places.File, opts settings.SiteOptions) error {
	tmpl, err := b.parse(filepath.Join(b.webDir, "index.html"))
	if err != nil {
		return err
	}
	c := b.inst.Config.In(b.lang.Tag)
	r := b.renderer()
	for _, view := range views {
		path := view + "/"
		if !b.hasView(view) {
			continue
		}
		p := page{Config: c, Logo: b.logo, StaticPages: opts.StaticPages,
			pageLinks: b.links(path),
			PageTitle: cmp.Or(c.Title, c.Name), MetaDesc: c.Description, Canonical: b.abs(path),
			NoIndex:      view == "saved" || view == "settings",
			TouchIcon:    fileExists(filepath.Join(b.out, "icon-192.png")),
			CustomScript: fileExists(filepath.Join(b.out, CustomScriptFile)),
			Feeds:        fileExists(filepath.Join(b.out, "data", "events.json")),
			Places:       b.hasView(placesDir),
			Commands:     b.commands}
		if key := viewTitles[view]; key != "" {
			p.PageTitle = b.texts.T(key) + " – " + c.Name
		}
		switch {
		case view == eventsDir && opts.StaticPages:
			p.Start, p.Months = newStartDay(events, b.clk), b.staticMonths(events)
			if all := periodsOf(events); len(all.days) > 0 {
				p.Kinds = b.kindLinks(all, &all.days[0], "", false)
			}
		case view == placesDir:
			p.MetaDesc = b.texts.T("backend.places.description") + " – " + c.Name
			if opts.StaticPages {
				p.PlaceGroups = b.placeGroups(pl, events)
			}
		}
		if err := os.MkdirAll(filepath.Join(b.dir(), path), 0o755); err != nil {
			return err
		}
		if err := r.render(tmpl, "index.html", &p, filepath.Join(b.dir(), path, "index.html")); err != nil {
			return err
		}
	}
	return nil
}

// siteJSON is data/site.json: instance.json plus, only with showVersion,
// the openLitfass version for the app's footer.
type siteJSON struct {
	instance.Config
	Version string `json:"version,omitempty"`
	// Feeds lists the calendar feeds (see feeds.go).
	Feeds *feedIndex `json:"feeds,omitempty"`
}

// footerVersion is the version shown in the footer: Version with
// showVersion, else "" so it appears nowhere on the public site.
func footerVersion(c instance.Config) string {
	if !c.ShowVersion {
		return ""
	}
	return strings.TrimPrefix(settings.Version, "v")
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose,omitempty"`
}

// manifestFile is the PWA web app manifest, one per interface language.
const manifestFile = "manifest.webmanifest"

// manifest builds the manifest of the language of b from instance.json. Icons:
// favicon.svg always (scalable, see makeFavicon), plus icon-192.png / icon-512.png if the
// instance ships them in site/ (recommended - some platforms ignore SVG
// icons when installing).
func (b *builder) manifest() map[string]any {
	c := b.inst.Config.In(b.lang.Tag)
	root := strings.Repeat("../", strings.Count(b.lang.Prefix, "/")) // from the directory of the language
	icons := []manifestIcon{{Src: root + FaviconFile, Sizes: "any", Type: "image/svg+xml"}}
	for _, size := range []string{"192", "512"} {
		name := "icon-" + size + ".png"
		if fileExists(filepath.Join(b.out, name)) {
			icons = append(icons, manifestIcon{Src: root + name, Sizes: size + "x" + size, Type: "image/png", Purpose: "any maskable"})
		}
	}
	m := map[string]any{
		"name":        c.Title,
		"short_name":  c.ShortName,
		"description": c.Description,
		"lang":        c.Language,
		// The identity of an installed app is its start address. This one is
		// that of the apps installed before every view had a page of its own,
		// wherever the site is, and the start page leads on to the events. An
		// "id" could not say the same without baseUrl: it is resolved against
		// the origin, not against the directory of the manifest.
		"start_url": "./",
		"scope":     cmp.Or(root, "./"),
		"display":   "standalone",
		"icons":     icons,
	}
	if c.ThemeColor != "" {
		m["theme_color"] = c.ThemeColor
		m["background_color"] = c.ThemeColor
	}
	return m
}

// swShellList and swShellEntry find the paths in the SHELL list of sw.js.
var (
	swShellList  = regexp.MustCompile(`const SHELL = \[([^\]]*)\]`)
	swShellEntry = regexp.MustCompile(`"([^"]+)"`)
)

// The pre-rendered start day in index.html is between these two tags.
const (
	startDayOpen  = `<div id="eventGroups">`
	startDayClose = `<div class="empty-state" id="emptyState"`
)

// stampServiceWorker replaces the __BUILD_ID__ placeholder in out/sw.js with
// a hash over the files the worker precaches (see web/sw.js): sw.js stays
// byte-identical while the app shell is unchanged, and any change to it gives
// visitors a new cache. It has to run after every shell file is written.
func stampServiceWorker(out string, langs []siteLanguage, bundles *bundled, assets map[string]string) error {
	path := filepath.Join(out, "sw.js")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	extras := shellExtras(langs)
	if bundles != nil {
		data = withoutShell(data, bundles.modules)
		extras = slices.Concat(bundles.shell, extras)
	}
	data = renameShell(withShell(data, extras), assets)
	if data, err = withAppPages(data, out, langs); err != nil {
		return err
	}
	id, err := shellID(out, data)
	if err != nil {
		return err
	}
	return os.WriteFile(path, bytes.ReplaceAll(data, []byte("__BUILD_ID__"), []byte(id)), 0o644) //nolint:gosec // path is sw.js inside the build directory created by Build
}

// The scripts of the pages that lead on.
const (
	startScript    = "js/start.js"
	languageScript = "js/language.js"
	redirectScript = "js/redirect.js"
	errorScript    = "js/error-language.js"
)

// shellExtras are the files to precache besides those in web/sw.js: for each
// language its start page, the app and the manifest, and with several languages
// the script that chooses one. The app is there once, for all views
// (withAppPages).
func shellExtras(langs []siteLanguage) []string {
	const perLanguage = 3
	extras := make([]string, 0, perLanguage*len(langs)+1)
	if len(langs) > 1 {
		extras = append(extras, languageScript)
	}
	for _, l := range langs {
		if l.Prefix != "" { // "./" is in web/sw.js
			extras = append(extras, l.Prefix)
		}
		extras = append(extras, l.Prefix+eventsDir+"/", l.Prefix+manifestFile)
	}
	return extras
}

// swAppPages is the empty list in web/sw.js that withAppPages fills.
const swAppPages = "const APP_PAGES = [];"

// withAppPages tells sw.js the addresses of the app, a list per language that
// begins with the precached one.
func withAppPages(sw []byte, out string, langs []siteLanguage) ([]byte, error) {
	pages := make([][]string, 0, len(langs))
	for _, l := range langs {
		var own []string
		for _, view := range views {
			if path := l.Prefix + view + "/"; fileExists(filepath.Join(out, filepath.FromSlash(path), "index.html")) {
				own = append(own, path)
			}
		}
		pages = append(pages, own)
	}
	list, err := json.Marshal(pages)
	if err != nil {
		return nil, err
	}
	return bytes.Replace(sw, []byte(swAppPages), []byte("const APP_PAGES = "+string(list)+";"), 1), nil
}

// withShell adds files to the end of the SHELL list of sw.js.
func withShell(sw []byte, files []string) []byte {
	list := swShellList.FindSubmatchIndex(sw)
	if list == nil || len(files) == 0 {
		return sw
	}
	end := len(bytes.TrimRight(sw[:list[3]], " \t\r\n"))
	var add bytes.Buffer
	for _, f := range files {
		fmt.Fprintf(&add, ",\n  %q", f)
	}
	return slices.Concat(sw[:end], add.Bytes(), sw[end:])
}

// withoutShell takes files off the SHELL list of sw.js.
func withoutShell(sw []byte, files []string) []byte {
	list := swShellList.FindSubmatchIndex(sw)
	if list == nil {
		return sw
	}
	var keep []string
	for _, m := range swShellEntry.FindAllSubmatch(sw[list[2]:list[3]], -1) {
		if name := string(m[1]); !slices.Contains(files, name) {
			keep = append(keep, fmt.Sprintf("\n  %q", name))
		}
	}
	return slices.Concat(sw[:list[2]], []byte(strings.Join(keep, ",")+"\n"), sw[list[3]:])
}

// renameShell gives the files of the SHELL list of sw.js their hashed names.
func renameShell(sw []byte, assets map[string]string) []byte {
	list := swShellList.FindSubmatchIndex(sw)
	if list == nil {
		return sw
	}
	renamed := swShellEntry.ReplaceAllFunc(sw[list[2]:list[3]], func(entry []byte) []byte {
		if hashed, ok := assets[string(entry[1:len(entry)-1])]; ok {
			return []byte(`"` + hashed + `"`)
		}
		return entry
	})
	return slices.Concat(sw[:list[2]], renamed, sw[list[3]:])
}

// shellID hashes sw.js and every file in its SHELL list as built in out. A
// listed file that does not exist is an error: the browser could not install
// the worker.
func shellID(out string, sw []byte) (string, error) {
	h := sha256.New()
	add := func(name string, content []byte) {
		fmt.Fprintf(h, "%s %d\n", name, len(content)) // the length keeps file boundaries distinct
		h.Write(content)
	}
	add("sw.js", sw)
	for _, name := range shellFiles(sw) {
		content, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil {
			return "", fmt.Errorf("precached file: %w", err)
		}
		if path.Base(name) == "index.html" {
			content = withoutStartDay(content)
		}
		add(name, content)
	}
	return hex.EncodeToString(h.Sum(nil)[:8]), nil
}

// shellFiles returns the SHELL list of sw.js as file names; "./" is
// index.html, as is a directory such as "en/".
func shellFiles(sw []byte) []string {
	list := swShellList.FindSubmatch(sw)
	if list == nil {
		return nil
	}
	var files []string
	for _, m := range swShellEntry.FindAllSubmatch(list[1], -1) {
		name := string(m[1])
		if strings.HasSuffix(name, "/") {
			name = path.Join(name, "index.html")
		}
		files = append(files, name)
	}
	return files
}

// withoutStartDay cuts the pre-rendered start day out of index.html: it
// changes daily, and the worker refreshes the page on every visit. Without
// the two tags the page stays whole, so the id changes too often rather than
// too rarely.
func withoutStartDay(page []byte) []byte {
	before, rest, ok := bytes.Cut(page, []byte(startDayOpen))
	if !ok {
		return page
	}
	_, after, ok := bytes.Cut(rest, []byte(startDayClose))
	if !ok {
		return page
	}
	return slices.Concat(before, after)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
