package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// buildBundles builds a site with static and embed pages from the real web/
// directory. siteFiles are the files of <instance>/site/.
func buildBundles(t *testing.T, opts settings.SiteOptions, siteFiles map[string]string) string {
	t.Helper()
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), swInstance)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), swEvents)
	for name, body := range siteFiles {
		writeFile(t, filepath.Join(instDir, "site", filepath.FromSlash(name)), body)
	}
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	opts.StaticPages, opts.Embed = true, true
	webDir := filepath.Join("..", "..", "..", "web")
	if err := Build(t.Context(), inst, webDir, out, opts, func() time.Time { return swDay1 }, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

func shellOf(t *testing.T, out string) []string {
	t.Helper()
	return shellFiles([]byte(readFile(t, filepath.Join(out, "sw.js"))))
}

func TestBuildLoadsBundles(t *testing.T) {
	// Act
	out := buildBundles(t, settings.SiteOptions{}, nil)

	// Assert
	for file, script := range map[string]string{
		"events/index.html": `src="../js/app.bundle.js"`,
		"events/a-1.html":   `src="../js/static.bundle.js"`,
		"embed.html":        `src="js/embed.bundle.js"`,
	} {
		page := plainNames(readFile(t, filepath.Join(out, filepath.FromSlash(file))))
		if !strings.Contains(page, script) {
			t.Errorf("%s lacks %s", file, script)
		}
		if strings.Contains(page, "modulepreload") {
			t.Errorf("%s still preloads modules", file)
		}
	}
}

func TestBuildPrecachesBundlesInsteadOfModules(t *testing.T) {
	// Act
	shell := shellOf(t, buildBundles(t, settings.SiteOptions{}, nil))

	// Assert
	var scripts []string
	for _, f := range shell {
		if strings.HasPrefix(f, "js/") {
			scripts = append(scripts, f)
		}
	}
	for i, f := range scripts {
		scripts[i] = plainNames(f)
	}
	want := []string{"js/start.js", "js/theme-init.js", "js/data.js", appBundle, staticBundle}
	if !slices.Equal(scripts, want) {
		t.Errorf("scripts in SHELL = %v, want %v", scripts, want)
	}
}

// The data is requested once: the bundle imports the file that the page loads.
func TestBundleImportsDataScript(t *testing.T) {
	out := buildBundles(t, settings.SiteOptions{}, nil)

	app := plainNames(readFile(t, hashedFile(t, out, appBundle)))

	if !strings.Contains(app, `from"./data.js"`) {
		t.Error("app.bundle.js does not import data.js")
	}
	if strings.Contains(app, "X-Openlitfass-Copy") {
		t.Error("app.bundle.js holds a copy of data.js")
	}
}

func TestBundleHasSourceMapOfTheModules(t *testing.T) {
	out := buildBundles(t, settings.SiteOptions{}, nil)

	var sourceMap struct {
		Sources        []string `json:"sources"`
		SourcesContent []string `json:"sourcesContent"`
	}
	data, err := os.ReadFile(hashedFile(t, out, appBundle) + ".map")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &sourceMap); err != nil {
		t.Fatal(err)
	}

	if !slices.Contains(sourceMap.Sources, "main.js") || !slices.Contains(sourceMap.Sources, "lib/filter.js") {
		t.Errorf("sources = %v, want the modules relative to js/", sourceMap.Sources)
	}
	if len(sourceMap.SourcesContent) != len(sourceMap.Sources) {
		t.Error("the source map lacks the sources' text")
	}
}

func TestBundleContainsInstanceModules(t *testing.T) {
	out := buildBundles(t, settings.SiteOptions{}, map[string]string{
		"js/ui/toast.js": `export function toast() { console.log("instance toast"); }`,
	})

	if app := readFile(t, hashedFile(t, out, appBundle)); !strings.Contains(app, "instance toast") {
		t.Error("app.bundle.js does not hold the module of site/js/")
	}
}

func TestBuildMinifiesStyleSheetsButNotTheTheme(t *testing.T) {
	const theme = "/* mine */\n:root {\n  --color-accent-500: #c1392b;\n}\n"

	out := buildBundles(t, settings.SiteOptions{}, map[string]string{"css/theme.css": theme})

	if css := readFile(t, filepath.Join(out, "css", "style.css")); strings.Count(css, "\n") > 2 || !strings.Contains(css, "sourceMappingURL=style.css.map") {
		t.Error("style.css is not minified with a source map")
	}
	if got := readFile(t, filepath.Join(out, "css", "theme.css")); got != theme {
		t.Errorf("theme.css = %q, want the instance's file unchanged", got)
	}
}

func TestBuildUnbundledLoadsModules(t *testing.T) {
	// Act
	out := buildBundles(t, settings.SiteOptions{Unbundled: true}, nil)

	// Assert
	if page := readFile(t, filepath.Join(out, eventsDir, "index.html")); !strings.Contains(page, `src="../js/main.js"`) || strings.Contains(page, "bundle") {
		t.Error("index.html does not load the modules")
	}
	requireMissing(t, out, appBundle, staticBundle, embedBundle)
	if !slices.Contains(shellOf(t, out), "js/main.js") {
		t.Error("SHELL lacks the modules")
	}
}

// An older or customised web dir names no bundle in index.html.
func TestBuildKeepsModulesOfWebDirWithoutBundles(t *testing.T) {
	root := t.TempDir()
	instDir, webDir, out := filepath.Join(root, "inst"), filepath.Join(root, "web"), filepath.Join(root, "out")
	writeFile(t, filepath.Join(instDir, "instance.json"), swInstance)
	writeFile(t, filepath.Join(webDir, "index.html"), `<script type="module" src="js/app.js"></script>`)
	writeFile(t, filepath.Join(webDir, "logo.svg"), `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path d="M0 0h1"/></svg>`)
	writeFile(t, filepath.Join(webDir, "js", "app.js"), "// app\n")
	writeFile(t, filepath.Join(webDir, "locales", "en.json"), "{}")
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}

	err = Build(t.Context(), inst, webDir, out, settings.SiteOptions{}, func() time.Time { return swDay1 }, nil)

	if err != nil {
		t.Fatal(err)
	}
	requireMissing(t, out, appBundle)
}

func TestBuildFailsOnModuleThatCannotBeBundled(t *testing.T) {
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), swInstance)
	writeFile(t, filepath.Join(instDir, "site", "js", "ui", "toast.js"), "export function toast( {")
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	webDir := filepath.Join("..", "..", "..", "web")

	err = Build(t.Context(), inst, webDir, filepath.Join(root, "out"), settings.SiteOptions{}, func() time.Time { return swDay1 }, nil)

	if err == nil || !strings.Contains(err.Error(), "toast.js") {
		t.Errorf("err = %v, want one naming the module", err)
	}
}
