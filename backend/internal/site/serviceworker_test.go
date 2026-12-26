package site

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// swEvents has an event on two consecutive days, so the start page differs
// between them.
const swEvents = `{"events":[
	{"id":"a-1","title":"Erster Tag","date":"2026-12-10","startTime":"20:00"},
	{"id":"b-1","title":"Zweiter Tag","date":"2026-12-11","startTime":"20:00"}]}`

// buildShell builds a site with static pages from the real web/ directory at
// the given time. siteFiles are the files of <instance>/site/.
func buildShell(t *testing.T, instanceJSON string, siteFiles map[string]string, now time.Time) string {
	t.Helper()
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), instanceJSON)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), swEvents)
	for name, body := range siteFiles {
		writeFile(t, filepath.Join(instDir, "site", filepath.FromSlash(name)), body)
	}
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	webDir := filepath.Join("..", "..", "..", "web")
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true}, func() time.Time { return now }, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

var (
	swDay1 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	swDay2 = swDay1.AddDate(0, 0, 1)
)

const swInstance = `{"name":"Testkiez"}`

func TestServiceWorkerIsIdenticalForUnchangedShell(t *testing.T) {
	// Act
	first := buildShell(t, swInstance, nil, swDay1)
	second := buildShell(t, swInstance, nil, swDay2)

	// Assert
	if readFile(t, filepath.Join(first, eventsDir, "index.html")) == readFile(t, filepath.Join(second, eventsDir, "index.html")) {
		t.Fatal("start pages are equal; the test needs different start days")
	}
	a, b := readFile(t, filepath.Join(first, "sw.js")), readFile(t, filepath.Join(second, "sw.js"))
	if a != b {
		t.Error("sw.js differs between two builds of the same input")
	}
	if !regexp.MustCompile("const CACHE = `\\$\\{PREFIX\\}[0-9a-f]{16}`;").MatchString(a) {
		t.Error("sw.js has no hash in the cache name")
	}
	if strings.Contains(a, "__BUILD_ID__") {
		t.Error("sw.js still contains the placeholder")
	}
}

func TestServiceWorkerChangesWithInstanceFiles(t *testing.T) {
	base := readFile(t, filepath.Join(buildShell(t, swInstance, nil, swDay1), "sw.js"))
	tests := []struct {
		name         string
		instanceJSON string
		siteFiles    map[string]string
	}{
		{"theme", swInstance, map[string]string{"css/theme.css": ":root{--x:1}"}},
		{"logo", swInstance, map[string]string{"logo.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path d="M0 0h1"/></svg>`}},
		{"title", `{"name":"Testkiez","title":"Neu"}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			out := buildShell(t, tt.instanceJSON, tt.siteFiles, swDay1)

			// Assert
			if readFile(t, filepath.Join(out, "sw.js")) == base {
				t.Error("sw.js is unchanged, visitors would keep the old shell")
			}
		})
	}
}

// Reads the list line by line, independently of shellFiles, so an entry the
// hash misses is noticed.
func TestEveryPrecachedFileIsPartOfTheID(t *testing.T) {
	// Arrange
	sw, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "sw.js"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(sw), "const SHELL = [")
	list, _, ok := strings.Cut(rest, "];")
	if !ok {
		t.Fatal("web/sw.js has no SHELL list")
	}
	var entries []string
	for line := range strings.Lines(list) {
		if e := strings.Trim(strings.TrimSpace(line), `",`); e != "" {
			entries = append(entries, e)
		}
	}
	for _, want := range []string{"./", "css/theme.css", "js/main.js", "favicon.svg"} {
		if !slices.Contains(entries, want) {
			t.Errorf("SHELL lacks %s", want)
		}
	}
	out := buildShell(t, swInstance, nil, swDay1)
	base, err := shellID(out, sw)
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		t.Run(entry, func(t *testing.T) {
			path := filepath.Join(out, filepath.FromSlash(entry))
			if entry == "./" {
				path = filepath.Join(out, "index.html")
			}
			original := readFile(t, path)
			t.Cleanup(func() { writeFile(t, path, original) })

			// Act
			writeFile(t, path, original+"\n")
			id, err := shellID(out, sw)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if id == base {
				t.Errorf("a change to %s does not change the id", entry)
			}
		})
	}
}

func TestStampServiceWorkerFailsOnMissingShellFile(t *testing.T) {
	// Arrange
	out := t.TempDir()
	writeFile(t, filepath.Join(out, "sw.js"), `const CACHE = "__BUILD_ID__"; const SHELL = ["js/gone.js"];`)

	// Act
	err := stampServiceWorker(out, nil, nil, nil)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "gone.js") {
		t.Errorf("err = %v, want one naming the missing file", err)
	}
}

func TestWithoutStartDayKeepsUnknownPageWhole(t *testing.T) {
	for _, page := range []string{"<p>a</p>", startDayOpen + "<p>a</p>"} {
		if got := string(withoutStartDay([]byte(page))); got != page {
			t.Errorf("withoutStartDay(%q) = %q, want it unchanged", page, got)
		}
	}
}

// The worker must precache every stylesheet the app or a static page links,
// or the page would be unstyled offline.
func TestEveryLinkedStylesheetIsPrecached(t *testing.T) {
	// Arrange
	web := filepath.Join("..", "..", "..", "web")
	sw, err := os.ReadFile(filepath.Join(web, "sw.js"))
	if err != nil {
		t.Fatal(err)
	}
	shell := shellFiles(sw)
	link := regexp.MustCompile(`href="(?:\{\{\.Assets\}\})?(?:\{\{asset ")?(css/[^"]+\.css)`)

	for _, page := range []string{"index.html", filepath.Join("templates", "layout.html")} {
		// Act
		found := link.FindAllStringSubmatch(readFile(t, filepath.Join(web, page)), -1)

		// Assert
		if len(found) == 0 {
			t.Errorf("%s links no stylesheet", page)
		}
		for _, m := range found {
			if !slices.Contains(shell, m[1]) {
				t.Errorf("SHELL lacks %s, linked in %s", m[1], page)
			}
		}
	}
}
