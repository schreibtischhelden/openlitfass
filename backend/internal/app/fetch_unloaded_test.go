package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// arrangeUnloaded writes the category registry, the previous events.json
// from testdata and one inbox event.
func arrangeUnloaded(t *testing.T, inst instance.Instance) {
	t.Helper()
	prev, err := os.ReadFile(filepath.Join("testdata", "previous-events.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inst.EventsOutput(), prev, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(inst.InboxDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inst.InboxDir(), "fest.json"), []byte(`{"title":"Neuer-Inbox-Termin","date":"2030-06-22"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

// checkTitles fails unless events.json holds every title of want and none
// of unwanted.
func checkTitles(t *testing.T, inst instance.Instance, want, unwanted []string) {
	t.Helper()
	out, err := os.ReadFile(inst.EventsOutput())
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range want {
		if !strings.Contains(string(out), `"`+title+`"`) {
			t.Errorf("events.json lacks %q:\n%s", title, out)
		}
	}
	for _, title := range unwanted {
		if strings.Contains(string(out), `"`+title+`"`) {
			t.Errorf("events.json holds %q:\n%s", title, out)
		}
	}
}

func TestFetchKeepsEventsWhenSourcesDirCannotBeListed(t *testing.T) {
	// Arrange: sources/ is a file, so it exists but can't be listed (as
	// root in the test container, permissions would not stop a listing).
	inst, _ := testInstance(t)
	arrangeUnloaded(t, inst)
	if err := os.WriteFile(inst.SourcesDir(), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	logger, logged := captureLog()

	// Act
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{}, fixedNow, logger)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !res.Written {
		t.Fatalf("nothing written: %+v", res)
	}
	checkTitles(t, inst,
		[]string{"Alpha-Termin", "Kaputt-Termin", "Leer-Termin", "Unlesbar-Termin", "Neuer-Inbox-Termin"},
		[]string{"Vergangen-Termin", "Alter-Inbox-Termin"})
	if want := []string{"alpha", "broken", "empty", "unreadable"}; !slices.Equal(res.Failed, want) {
		t.Errorf("failed = %v, want %v", res.Failed, want)
	}
	if want := `level=ERROR msg="sources directory cannot be listed, no source is fetched this run, the sources of the previous run keep their events" dir=` + inst.SourcesDir() + " "; !strings.Contains(logged.String(), want) {
		t.Errorf("log = %q, want %q", logged, want)
	}
}

//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func TestFetchKeepsEventsOfSourceFilesThatCannotBeLoaded(t *testing.T) {
	// Arrange: an invalid, an empty and an unreadable source file next to
	// a working source "open".
	inst, _ := testInstance(t)
	arrangeUnloaded(t, inst)
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `[{"id":"o1","title":"Offen-Termin","start":"2030-06-17 10:00"}]`)
	}))
	defer open.Close()
	writeJSONSource(t, inst, "open", open.URL+"/events")
	for name, content := range map[string]string{"broken": `{"type":`, "empty": " \n"} {
		if err := os.WriteFile(filepath.Join(inst.SourcesDir(), name+".json"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(inst.SourcesDir(), "gone"), filepath.Join(inst.SourcesDir(), "unreadable.json")); err != nil {
		t.Fatal(err)
	}
	logger, logged := captureLog()

	// Act
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{AllowPrivateAddresses: true}, fixedNow, logger)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	checkTitles(t, inst,
		[]string{"Offen-Termin", "Kaputt-Termin", "Leer-Termin", "Unlesbar-Termin", "Neuer-Inbox-Termin"},
		[]string{"Alpha-Termin", "Vergangen-Termin", "Alter-Inbox-Termin"})
	if want := []string{"broken", "empty", "unreadable"}; !slices.Equal(res.Failed, want) {
		t.Errorf("failed = %v, want %v", res.Failed, want)
	}
	for _, name := range []string{"broken", "empty", "unreadable"} {
		var lines []string
		for _, line := range strings.Split(logged.String(), "\n") {
			if strings.Contains(line, "level=ERROR") && strings.Contains(line, " source="+name+" ") {
				lines = append(lines, line)
			}
		}
		file := filepath.Join(inst.SourcesDir(), name+".json")
		if len(lines) != 1 || !strings.Contains(lines[0], file) {
			t.Errorf("error lines for %s = %q, want one naming %s", name, lines, file)
		}
	}
	for _, run := range res.PerSource {
		if run.Name == "broken" && (run.Err == nil || run.Carried != 1) {
			t.Errorf("broken run = %+v, want its error and one carried event", run)
		}
	}
}

func TestFetchWarnsAboutMissingSourcesAndInbox(t *testing.T) {
	// Arrange: neither sources/ nor inbox/ exist.
	inst, _ := testInstance(t)
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(inst.EventsOutput())
	if err != nil {
		t.Fatal(err)
	}
	logger, logged := captureLog()

	// Act
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{}, fixedNow, logger)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(inst.EventsOutput())
	if res.Written || !bytes.Equal(after, before) {
		t.Errorf("events.json rewritten: %s", after)
	}
	for _, want := range []string{
		`level=WARN msg="sources directory does not exist, no source is fetched" dir=` + inst.SourcesDir(),
		`level=WARN msg="inbox directory does not exist, no inbox events" dir=` + inst.InboxDir(),
	} {
		if !strings.Contains(logged.String(), want) {
			t.Errorf("log = %q, want %q", logged, want)
		}
	}
}

func TestFetchWritesLastSuccessOfThisRunToSourcesJSON(t *testing.T) {
	// Arrange: one working source whose file has no status yet; the run
	// reads the source files once, before it writes the status back.
	inst, _ := testInstance(t)
	arrangeUnloaded(t, inst)
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `[{"id":"o1","title":"Offen-Termin","start":"2030-06-17 10:00"}]`)
	}))
	defer open.Close()
	writeJSONSource(t, inst, "open", open.URL+"/events")

	// Act
	if _, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{AllowPrivateAddresses: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	// Assert
	file, err := os.ReadFile(filepath.Join(inst.SourcesDir(), "open.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c config.SourceConfig
	if err := json.Unmarshal(file, &c); err != nil || c.Status == nil || c.Status.LastSuccess == "" {
		t.Fatalf("status not written to open.json: %v %s", err, file)
	}
	out, err := os.ReadFile(inst.Path("data", "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"lastSuccess": "`+c.Status.LastSuccess+`"`) && !strings.Contains(string(out), `"lastSuccess":"`+c.Status.LastSuccess+`"`) {
		t.Errorf("sources.json lacks lastSuccess %s:\n%s", c.Status.LastSuccess, out)
	}
}
