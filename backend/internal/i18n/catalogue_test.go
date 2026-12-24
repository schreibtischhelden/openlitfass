package i18n

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The checks of the shipped catalogues for the Go side; those for the front
// end and between the languages are in web/js/i18n.test.js.

var webDir = filepath.Join("..", "..", "..", "web")

// Keys are always written out where they are used. In Go code that is a call
// of T, N or errorText, or a list of keys (dates.go).
var (
	goKey       = regexp.MustCompile(`(?:\.[TN]|errorText)\("([^"]+)"|"(backend\.[A-Za-z.]+)"`)
	templateKey = regexp.MustCompile(`[{(]\s*[tn] "([^"]+)"`)
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// templates returns the text of index.html and the templates by path.
func templates(t *testing.T) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(webDir, "templates", "*.html"))
	if err != nil || len(paths) < 5 {
		t.Fatalf("templates not found: %v, err %v", paths, err)
	}
	pages := map[string]string{}
	for _, p := range append(paths, filepath.Join(webDir, "index.html")) {
		pages[p] = readFile(t, p)
	}
	return pages
}

// usedKeys returns the keys in the Go code and the templates, with a file
// that uses each.
func usedKeys(t *testing.T) map[string]string {
	t.Helper()
	used := map[string]string{}
	add := func(file, text string, pattern *regexp.Regexp) {
		for _, m := range pattern.FindAllStringSubmatch(text, -1) {
			used[strings.Join(m[1:], "")] = file
		}
	}
	for file, text := range templates(t) {
		add(file, text, templateKey)
	}
	err := filepath.WalkDir("..", func(p string, _ fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			add(p, readFile(t, p), goKey)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return used
}

func TestEveryKeyUsedExists(t *testing.T) {
	base, err := Load(webDir, Base)
	if err != nil {
		t.Fatal(err)
	}
	used := usedKeys(t)
	if len(used) < 90 {
		t.Fatalf("only %d keys found", len(used))
	}
	for key, file := range used {
		_, plain := base.lookup(key)
		_, plural := base.lookup(key + ".other")
		if !plain && !plural {
			t.Errorf("%s: no text for %q", file, key)
		}
	}
}

func TestEveryBackendKeyIsUsed(t *testing.T) {
	base, err := Load(webDir, Base)
	if err != nil {
		t.Fatal(err)
	}
	used := usedKeys(t)
	for key := range base.texts {
		if !strings.HasPrefix(key, BackendPrefix) {
			continue
		}
		_, plain := used[key]
		_, plural := used[strings.TrimSuffix(strings.TrimSuffix(key, ".one"), ".other")]
		if !plain && !plural {
			t.Errorf("%q is not used", key)
		}
	}
}

// Text outside the catalogue: words between the tags or in an attribute that
// visitors see or hear.
func TestTemplatesHoldNoText(t *testing.T) {
	remove := regexp.MustCompile(`(?s)<!--.*?-->|\{\{.*?\}\}`)
	tags := regexp.MustCompile(`(?s)<[^>]*>`)
	attribute := regexp.MustCompile(`(?:aria-label|alt|placeholder|title|data-[a-z]+-label)="[^"]*\p{L}[^"]*"`)
	words := regexp.MustCompile(`\p{L}{2,}`)
	for file, text := range templates(t) {
		text = remove.ReplaceAllString(text, "")
		for _, found := range attribute.FindAllString(text, -1) {
			// "{{.Name}} (iCalendar)" names the format, not translated.
			if found != `title=" (iCalendar)"` {
				t.Errorf("%s: text in %s", file, found)
			}
		}
		for _, found := range words.FindAllString(tags.ReplaceAllString(text, ""), -1) {
			if found != "openLitfass" {
				t.Errorf("%s: text %q", file, found)
			}
		}
	}
}
