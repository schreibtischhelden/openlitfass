package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evanw/esbuild/pkg/api"

	"openlitfass/backend/internal/instance"
)

// Bundling: build-site puts the ES modules of web/js/ together into one
// minified file per kind of page, with a source map next to it. The modules
// stay the source and are published as before (pages of an instance may load
// them, see js/settings.js); only the built pages use the bundles.
//
//	js/app.bundle.js     index.html (main.js and what it imports)
//	js/static.bundle.js  the static pages (templates/layout.html)
//	js/embed.bundle.js   embed.html
//
// js/data.js stays a file of its own, minified in place: it requests the data
// before the app has arrived, and app.bundle.js imports it, so that it runs
// once. The bundles are in js/ like the modules, because those address files
// relative to their own URL (import.meta.url).
//
// The core's style sheets are minified in place, each with its source map.
// They stay separate files: css/theme.css, the instance's own, which is left as
// it is, belongs between tokens.css and the rest.
//
// A web directory whose index.html does not name appBundle (older or
// customised) is built without bundles: its pages load the modules.

const (
	appBundle    = "js/app.bundle.js"
	staticBundle = "js/static.bundle.js"
	embedBundle  = "js/embed.bundle.js"
	dataScript   = "js/data.js"
)

// bundleTarget is the language level of the front end (tsconfig.base.json).
const bundleTarget = api.ES2022

// bundled describes what bundle has written.
type bundled struct {
	// modules are the files, relative to the output, that the bundles of the
	// app and the static pages contain and so need not be precached.
	modules []string
	// shell are the bundles that sw.js precaches instead.
	shell []string
}

// bundle writes the bundles into b.out, from the modules there (so that the
// instance's own files in site/js/ are part of them). It returns nil without
// bundling.
func (b *builder) bundle(embed bool) (*bundled, error) {
	index, err := os.ReadFile(filepath.Join(b.webDir, "index.html"))
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !strings.Contains(string(index), appBundle)) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	root, err := filepath.Abs(b.out)
	if err != nil {
		return nil, err
	}

	result := &bundled{shell: []string{appBundle, staticBundle}}
	app := bundleOptions(root, appBundle)
	app.EntryPoints = []string{"js/main.js"}
	app.Plugins = []api.Plugin{externalData}

	static := bundleOptions(root, staticBundle)
	static.Stdin = &api.StdinOptions{
		// The order is that of the script elements they replace.
		Contents:   `import "./static-frame.js"; import "./static-page.js"; import "./ui/language-menu.js";`,
		ResolveDir: filepath.Join(root, "js"),
		Sourcefile: "static-entry.js",
	}

	builds := []api.BuildOptions{app, static}
	if embed {
		o := bundleOptions(root, embedBundle)
		o.EntryPoints = []string{"js/embed.js"}
		builds = append(builds, o)
	}
	for _, o := range builds {
		if err := b.ctx.Err(); err != nil {
			return nil, err
		}
		modules, err := runBundle(o)
		if err != nil {
			return nil, err
		}
		// embed.html registers no service worker.
		if !strings.HasSuffix(filepath.ToSlash(o.Outfile), embedBundle) {
			result.modules = append(result.modules, modules...)
		}
	}

	// data.js last: the bundles above have read the module it replaces.
	sheets, err := b.styleSheets()
	if err != nil {
		return nil, err
	}
	for _, file := range append(sheets, dataScript) {
		if err := b.ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := runBundle(minifyOptions(root, file)); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// styleSheets are the core's style sheets, relative to the output, without
// the theme.
func (b *builder) styleSheets() ([]string, error) {
	files, err := filepath.Glob(filepath.Join(b.webDir, "css", "*.css"))
	if err != nil {
		return nil, err
	}
	var sheets []string
	for _, f := range files {
		if name := "css/" + filepath.Base(f); name != instance.ThemeFile {
			sheets = append(sheets, name)
		}
	}
	return sheets, nil
}

// minifyOptions minify one file in place, without following its imports.
func minifyOptions(root, file string) api.BuildOptions {
	o := bundleOptions(root, file)
	o.EntryPoints = []string{file}
	o.Bundle = false
	o.AllowOverwrite = true
	return o
}

// bundleOptions are the options of every bundle: out is relative to root.
func bundleOptions(root, out string) api.BuildOptions {
	return api.BuildOptions{
		AbsWorkingDir:     root,
		Outfile:           filepath.Join(root, filepath.FromSlash(out)),
		Bundle:            true,
		Write:             true,
		Metafile:          true,
		Format:            api.FormatESModule,
		Platform:          api.PlatformBrowser,
		Target:            bundleTarget,
		Charset:           api.CharsetUTF8, // the texts are not ASCII only
		MinifyWhitespace:  true,
		MinifyIdentifiers: true,
		MinifySyntax:      true,
		Sourcemap:         api.SourceMapLinked,
		LogLevel:          api.LogLevelSilent,
		// The options are complete: no tsconfig.json of the surroundings.
		TsconfigRaw: "{}",
	}
}

// externalData keeps every import of data.js an import of the file next to the
// bundle.
var externalData = api.Plugin{
	Name: "external-data",
	Setup: func(p api.PluginBuild) {
		p.OnResolve(api.OnResolveOptions{Filter: `(^|/)data\.js$`}, func(api.OnResolveArgs) (api.OnResolveResult, error) {
			return api.OnResolveResult{Path: "./" + path.Base(dataScript), External: true}, nil
		})
	},
}

// runBundle runs one build and returns the modules that went into it.
func runBundle(o api.BuildOptions) ([]string, error) {
	res := api.Build(o)
	if len(res.Errors) > 0 {
		msgs := api.FormatMessages(res.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage})
		return nil, fmt.Errorf("bundle %s: %s", filepath.Base(o.Outfile), strings.TrimSpace(strings.Join(msgs, "")))
	}
	var meta struct {
		Inputs map[string]json.RawMessage `json:"inputs"`
	}
	if err := json.Unmarshal([]byte(res.Metafile), &meta); err != nil {
		return nil, fmt.Errorf("bundle %s: metafile: %w", filepath.Base(o.Outfile), err)
	}
	modules := make([]string, 0, len(meta.Inputs))
	for name := range meta.Inputs {
		modules = append(modules, name)
	}
	slices.Sort(modules)
	return modules, nil
}
