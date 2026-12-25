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
// The bundles and data.js are written under hashed names (assets.go), and the
// app bundle imports data.js under that name.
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

	static := bundleOptions(root, staticBundle)
	static.Stdin = &api.StdinOptions{
		// The order is that of the script elements they replace.
		Contents:   `import "./static-frame.js"; import "./static-page.js"; import "./ui/language-menu.js";`,
		ResolveDir: filepath.Join(root, "js"),
		Sourcefile: "static-entry.js",
	}

	// data.js first: the app bundle imports it under its hashed name.
	data := minifyOptions(root, dataScript)
	js, sourceMap, _, err := runBundle(data)
	if err != nil {
		return nil, err
	}
	if err := b.addAsset(dataScript, js, sourceMap); err != nil {
		return nil, err
	}
	app.Plugins = []api.Plugin{externalData(b.asset(dataScript))}

	builds := []scriptBuild{{appBundle, app}, {staticBundle, static}}
	if embed {
		o := bundleOptions(root, embedBundle)
		o.EntryPoints = []string{"js/embed.js"}
		builds = append(builds, scriptBuild{embedBundle, o})
	}
	if result.modules, err = b.writeBundles(builds); err != nil {
		return nil, err
	}

	// In place last: the bundles above have read the modules. data.js stays
	// under its plain name too, for the unbundled modules that import it.
	sheets, err := b.styleSheets()
	if err != nil {
		return nil, err
	}
	for _, file := range append(sheets, dataScript) {
		if err := b.ctx.Err(); err != nil {
			return nil, err
		}
		o := minifyOptions(root, file)
		o.Write = true
		if _, _, _, err := runBundle(o); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// scriptBuild is one bundle and its name without the hash.
type scriptBuild struct {
	name    string
	options api.BuildOptions
}

// writeBundles writes the bundles under their hashed names and returns the
// modules that sw.js then need not precache.
func (b *builder) writeBundles(builds []scriptBuild) ([]string, error) {
	var precached []string
	for _, build := range builds {
		if err := b.ctx.Err(); err != nil {
			return nil, err
		}
		js, sourceMap, modules, err := runBundle(build.options)
		if err != nil {
			return nil, err
		}
		if err := b.addAsset(build.name, js, sourceMap); err != nil {
			return nil, err
		}
		// embed.html registers no service worker.
		if build.name != embedBundle {
			precached = append(precached, modules...)
		}
	}
	return precached, nil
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
// bundle, under the name file.
func externalData(file string) api.Plugin {
	return api.Plugin{
		Name: "external-data",
		Setup: func(p api.PluginBuild) {
			p.OnResolve(api.OnResolveOptions{Filter: `(^|/)data\.js$`}, func(api.OnResolveArgs) (api.OnResolveResult, error) {
				return api.OnResolveResult{Path: "./" + path.Base(file), External: true}, nil
			})
		},
	}
}

// runBundle runs one build and returns the file, its source map and the
// modules that went into it. Without Write the two are not on disk.
func runBundle(o api.BuildOptions) (out, sourceMap []byte, modules []string, err error) {
	res := api.Build(o)
	if len(res.Errors) > 0 {
		msgs := api.FormatMessages(res.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage})
		return nil, nil, nil, fmt.Errorf("bundle %s: %s", filepath.Base(o.Outfile), strings.TrimSpace(strings.Join(msgs, "")))
	}
	for _, f := range res.OutputFiles {
		if strings.HasSuffix(f.Path, ".map") {
			sourceMap = f.Contents
		} else {
			out = f.Contents
		}
	}
	var meta struct {
		Inputs map[string]json.RawMessage `json:"inputs"`
	}
	if err := json.Unmarshal([]byte(res.Metafile), &meta); err != nil {
		return nil, nil, nil, fmt.Errorf("bundle %s: metafile: %w", filepath.Base(o.Outfile), err)
	}
	modules = make([]string, 0, len(meta.Inputs))
	for name := range meta.Inputs {
		modules = append(modules, name)
	}
	slices.Sort(modules)
	return out, sourceMap, modules, nil
}
