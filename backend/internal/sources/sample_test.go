package sources

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

// sampleNow is 2026-06-15 12:00 in Berlin; the samples below have one
// event before it, one inside daysAhead (7) and one beyond.
var sampleNow = time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)

func sampleOpts() SampleOptions {
	return SampleOptions{Timezone: "Europe/Berlin", Now: sampleNow}
}

func eventTitles(events []model.Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.Title)
	}
	return out
}

func droppedReasons(d []DroppedEvent) map[string]string {
	out := make(map[string]string, len(d))
	for _, e := range d {
		out[e.Event.Title] = e.Reason
	}
	return out
}

// checkWindow checks the result of a sample with the events "past" (June
// 1), "soon" (June 18) and "later" (August 1) and daysAhead 7.
func checkWindow(t *testing.T, res SampleResult) {
	t.Helper()
	if got := strings.Join(eventTitles(res.Events), ","); got != "past,soon,later" {
		t.Errorf("Events = %s, want past,soon,later", got)
	}
	if got := strings.Join(eventTitles(res.Kept), ","); got != "soon" {
		t.Errorf("Kept = %s, want soon", got)
	}
	want := map[string]string{"past": DropPast, "later": DropDaysAhead}
	got := droppedReasons(res.Dropped)
	if len(got) != len(want) {
		t.Errorf("Dropped = %v, want %v", got, want)
	}
	for title, reason := range want {
		if got[title] != reason {
			t.Errorf("Dropped[%s] = %q, want %q", title, got[title], reason)
		}
	}
}

func TestRunSampleHTML(t *testing.T) {
	t.Parallel()
	source := `{
	  "name": "sample-html",
	  "type": "html",
	  "url": "https://venue.example/events",
	  "daysAhead": 7,
	  "itemSelector": "li",
	  "extract": { "title": "h3", "start": ".when", "link": { "selector": "a", "attr": "href" } },
	  "mapping": {
	    "title": { "path": "title" },
	    "url": { "path": "link" },
	    "start": { "path": "start", "format": "2006-01-02 15:04" }
	  }
	}`
	sample := `<ul>
	  <li><h3>past</h3><span class="when">2026-06-01 19:00</span><a href="/a">a</a></li>
	  <li><h3>soon</h3><span class="when">2026-06-18 19:00</span><a href="/b">b</a></li>
	  <li><h3>later</h3><span class="when">2026-08-01 19:00</span><a href="/c">c</a></li>
	</ul>`

	res, err := RunSample([]byte(source), []byte(sample), sampleOpts())
	if err != nil {
		t.Fatal(err)
	}

	checkWindow(t, res)
	if res.Config.Name != "sample-html" {
		t.Errorf("Config.Name = %q", res.Config.Name)
	}
	if e := res.Kept[0]; e.Date != "2026-06-18" || e.StartTime != "19:00" || e.URL != "https://venue.example/b" {
		t.Errorf("kept event = %s %s %s", e.Date, e.StartTime, e.URL)
	}
}

func TestRunSampleJSONReadsOnlyTheSample(t *testing.T) {
	t.Parallel()
	source := `{
	  "type": "json",
	  "daysAhead": 7,
	  "itemsPath": "events",
	  "nextPath": "next",
	  "mapping": {
	    "sourceId": { "path": "id" },
	    "title": { "path": "title" },
	    "start": { "path": "start", "format": "2006-01-02 15:04" }
	  }
	}`
	sample := `{"next": "https://api.example/page/2", "events": [
	  {"id": "1", "title": "past", "start": "2026-06-01 19:00"},
	  {"id": "2", "title": "soon", "start": "2026-06-18 19:00"},
	  {"id": "3", "title": "later", "start": "2026-08-01 19:00"}
	]}`

	res, err := RunSample([]byte(source), []byte(sample), sampleOpts())
	if err != nil {
		t.Fatal(err)
	}

	checkWindow(t, res)
	if id := res.Kept[0].Source.SourceID; id != "2" {
		t.Errorf("SourceID = %q, want 2", id)
	}
}

func TestRunSampleJSONParseError(t *testing.T) {
	t.Parallel()
	source := `{"type": "json", "itemsPath": "events", "mapping": {"title": {"path": "title"}}}`

	_, err := RunSample([]byte(source), []byte(`{"items": []}`), sampleOpts())

	if err == nil || !strings.Contains(err.Error(), `itemsPath "events" not found`) {
		t.Fatalf("err = %v", err)
	}
}

func TestRunSampleRSS(t *testing.T) {
	t.Parallel()
	source := `{
	  "type": "rss",
	  "daysAhead": 7,
	  "mapping": {
	    "title": { "path": "title" },
	    "url": { "path": "link" },
	    "start": { "path": "pubdate", "format": "Mon, 02 Jan 2006 15:04:05 -0700" }
	  }
	}`
	sample := `<?xml version="1.0"?><rss version="2.0"><channel>
	  <item><title>past</title><link>https://venue.example/a</link><pubDate>Mon, 01 Jun 2026 19:00:00 +0200</pubDate></item>
	  <item><title>soon</title><link>https://venue.example/b</link><pubDate>Thu, 18 Jun 2026 19:00:00 +0200</pubDate></item>
	  <item><title>later</title><link>https://venue.example/c</link><pubDate>Sat, 01 Aug 2026 19:00:00 +0200</pubDate></item>
	</channel></rss>`

	res, err := RunSample([]byte(source), []byte(sample), sampleOpts())
	if err != nil {
		t.Fatal(err)
	}

	checkWindow(t, res)
}

const sampleICal = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" +
	"BEGIN:VEVENT\r\nUID:a\r\nSUMMARY:past\r\nDTSTART:20260601T170000Z\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:b\r\nSUMMARY:soon\r\nDTSTART:20260618T170000Z\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:c\r\nSUMMARY:later\r\nDTSTART:20260801T170000Z\r\nEND:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func TestRunSampleICal(t *testing.T) {
	t.Parallel()
	source := `{"type": "ical", "daysAhead": 7}`

	res, err := RunSample([]byte(source), []byte(sampleICal), sampleOpts())
	if err != nil {
		t.Fatal(err)
	}

	// "past" lies before the window Fetch would use; RunSample still
	// reports it, as dropped.
	checkWindow(t, res)
	if got := res.Kept[0].StartTime; got != "19:00" {
		t.Errorf("StartTime = %q, want 19:00 (Berlin)", got)
	}
}

func TestRunSampleTimezone(t *testing.T) {
	t.Parallel()
	opts := sampleOpts()
	opts.Timezone = "America/New_York"

	res, err := RunSample([]byte(`{"type": "ical", "daysAhead": 7}`), []byte(sampleICal), opts)
	if err != nil {
		t.Fatal(err)
	}

	if got := res.Kept[0].StartTime; got != "13:00" {
		t.Errorf("StartTime = %q, want 13:00 (New York)", got)
	}
}

func TestRunSampleNotICal(t *testing.T) {
	t.Parallel()
	_, err := RunSample([]byte(`{"type": "ical"}`), []byte("<html></html>"), sampleOpts())

	if err == nil || !strings.Contains(err.Error(), "not an iCalendar file") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunSampleReportsFilterReasons(t *testing.T) {
	t.Parallel()
	source := `{
	  "type": "json",
	  "categoryFilter": { "deny": ["Intern"] },
	  "include": [{ "field": "title", "regex": "^(keep|drop)" }],
	  "exclude": [{ "field": "title", "regex": "drop" }],
	  "mapping": {
	    "title": { "path": "title" },
	    "category": { "path": "cat" },
	    "start": { "path": "start", "format": "2006-01-02 15:04" }
	  }
	}`
	sample := `[
	  {"title": "keep", "cat": "Konzert", "start": "2026-06-20 19:00"},
	  {"title": "keep internal", "cat": "Intern", "start": "2026-06-20 19:00"},
	  {"title": "other", "cat": "Konzert", "start": "2026-06-20 19:00"},
	  {"title": "drop", "cat": "Konzert", "start": "2026-06-20 19:00"}
	]`

	res, err := RunSample([]byte(source), []byte(sample), sampleOpts())
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(eventTitles(res.Kept), ","); got != "keep" {
		t.Errorf("Kept = %s, want keep", got)
	}
	want := map[string]string{"keep internal": DropCategoryFilter, "other": DropInclude, "drop": DropExclude}
	got := droppedReasons(res.Dropped)
	for title, reason := range want {
		if got[title] != reason {
			t.Errorf("Dropped[%s] = %q, want %q", title, got[title], reason)
		}
	}
}

func TestRunSamplePresets(t *testing.T) {
	t.Parallel()
	preset := config.Preset{
		Name:   "widget",
		Params: map[string]config.PresetParam{"host": {Required: true}},
		Source: json.RawMessage(`{
		  "type": "json",
		  "url": "https://{host}/events.json",
		  "mapping": { "title": { "path": "title" }, "url": { "default": "https://{host}/" } }
		}`),
	}
	opts := sampleOpts()
	opts.Presets = []config.Preset{preset}
	source := `{"preset": "widget", "params": {"host": "venue.example"}}`

	res, err := RunSample([]byte(source), []byte(`[{"title": "undated"}]`), opts)
	if err != nil {
		t.Fatal(err)
	}

	if res.Config.URL != "https://venue.example/events.json" {
		t.Errorf("Config.URL = %q", res.Config.URL)
	}
	if len(res.Kept) != 1 || res.Kept[0].URL != "https://venue.example/" {
		t.Errorf("Kept = %+v", res.Kept)
	}

	_, err = RunSample([]byte(`{"preset": "infomax"}`), nil, opts)
	if err == nil || !strings.Contains(err.Error(), `unknown preset "infomax"`) {
		t.Errorf("preset outside opts.Presets: err = %v", err)
	}
}

func TestRunSampleShippedPresets(t *testing.T) {
	t.Parallel()
	_, err := RunSample([]byte(`{"preset": "infomax"}`), nil, sampleOpts())

	if err == nil || !strings.Contains(err.Error(), "missing parameter(s)") {
		t.Fatalf("err = %v, want the shipped infomax preset's missing parameters", err)
	}
}

func TestRunSampleErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		source string
		opts   SampleOptions
		want   string
	}{
		"invalid json":     {`{`, sampleOpts(), "invalid json"},
		"unsupported type": {`{"type": "wcs"}`, sampleOpts(), `type "wcs" is not supported`},
		"unknown timezone": {`{"type": "ical"}`, SampleOptions{Timezone: "Mars/Olympus"}, "timezone"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := RunSample([]byte(c.source), []byte(sampleICal), c.opts)

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}
