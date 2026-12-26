package site

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
)

var hashInName = regexp.MustCompile(`\.[0-9a-f]{10}\.(js|css)`)

// plainNames takes the hashes out of the file names in s.
func plainNames(s string) string { return hashInName.ReplaceAllString(s, ".$1") }

// hashedFile is the one file of the build in out with the hashed form of name.
func hashedFile(t *testing.T, out, name string) string {
	t.Helper()
	ext := path.Ext(name)
	pattern := strings.TrimSuffix(name, ext) + "." + strings.Repeat("[0-9a-f]", 10) + ext
	found, err := filepath.Glob(filepath.Join(out, filepath.FromSlash(pattern)))
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("%s: %d hashed files, want one", name, len(found))
	}
	return found[0]
}

func TestAssetNamesFollowTheContent(t *testing.T) {
	// Act
	first := buildBundles(t, settings.SiteOptions{}, nil)
	again := buildBundles(t, settings.SiteOptions{}, nil)
	changed := buildBundles(t, settings.SiteOptions{}, map[string]string{
		"js/ui/toast.js": `export function toast() { console.log("other"); }`,
		"css/theme.css":  ":root { --color-accent-500: #c1392b; }",
	})

	// Assert
	for name, differs := range map[string]bool{appBundle: true, "css/theme.css": true, "css/style.css": false, dataScript: false} {
		a := filepath.Base(hashedFile(t, first, name))
		if b := filepath.Base(hashedFile(t, again, name)); a != b {
			t.Errorf("%s: %s and %s from the same sources", name, a, b)
		}
		if b := filepath.Base(hashedFile(t, changed, name)); (a != b) != differs {
			t.Errorf("%s: %s and %s, want different: %v", name, a, b, differs)
		}
	}
}

func TestPagesAndWorkerNameOnlyHashedAssets(t *testing.T) {
	out := buildBundles(t, settings.SiteOptions{}, nil)

	// The modules that stay plain are only loaded unbundled.
	plain := regexp.MustCompile(`(src|href)="(\.\./)*(css/[a-z]+|js/(theme-init|start|redirect|data|app\.bundle|static\.bundle|embed\.bundle))\.(js|css)"`)
	for _, page := range []string{"index.html", "404.html", "embed.html", "embed.html", "events/index.html", "events/a-1.html"} {
		body := readFile(t, filepath.Join(out, filepath.FromSlash(page)))
		if found := plain.FindString(body); found != "" {
			t.Errorf("%s names %s", page, found)
		}
	}
	for _, f := range shellOf(t, out) {
		if (strings.HasSuffix(f, ".css") || f == appBundle || f == dataScript) && !hashInName.MatchString(f) {
			t.Errorf("SHELL names %s", f)
		}
	}
}

// Each hashed file names its own source map, and the app bundle the data
// script that the page loads.
func TestHashedFilesNameEachOther(t *testing.T) {
	out := buildBundles(t, settings.SiteOptions{}, nil)

	for _, name := range []string{appBundle, dataScript, "css/style.css"} {
		file := hashedFile(t, out, name)
		if body := readFile(t, file); !strings.Contains(body, "sourceMappingURL="+filepath.Base(file)+".map") {
			t.Errorf("%s does not name its source map", filepath.Base(file))
		}
		readFile(t, file+".map")
	}
	data := filepath.Base(hashedFile(t, out, dataScript))
	if app := readFile(t, hashedFile(t, out, appBundle)); !strings.Contains(app, `from"./`+data+`"`) {
		t.Errorf("app.bundle.js does not import %s", data)
	}
	if page := readFile(t, filepath.Join(out, eventsDir, "index.html")); !strings.Contains(page, `src="../js/`+data+`"`) {
		t.Errorf("index.html does not load %s", data)
	}
}

func TestUnbundledHashesStylesButNoModules(t *testing.T) {
	out := buildBundles(t, settings.SiteOptions{Unbundled: true}, nil)

	page := readFile(t, filepath.Join(out, eventsDir, "index.html"))

	hashedFile(t, out, "css/style.css")
	if !strings.Contains(page, `src="../js/data.js"`) || !strings.Contains(page, `src="../js/main.js"`) {
		t.Error("index.html does not load the modules under their names")
	}
}
