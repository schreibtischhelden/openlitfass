package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

// widgetServer imitates a widget like infomax: the list page only carries
// event ids, /items renders the entries for the requested ids.
type widgetServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []string
	times    []time.Time
}

func newWidgetServer(t *testing.T) *widgetServer {
	t.Helper()
	ws := &widgetServer{}
	day := time.Now().AddDate(0, 0, 2).Format("02.01.2006")
	mux := http.NewServeMux()
	mux.HandleFunc("/list", func(w http.ResponseWriter, r *http.Request) {
		ws.record(r)
		fmt.Fprint(w, `<html><body>
<div class="day" data-idents="ev_1,ev_2"></div>
<div class="day" data-idents="ev_2, ev_3,"></div>
<a class="more" href="/detail/1">1</a><a class="more" href="detail/2">2</a><a class="more" href="/detail/3">3</a>
</body></html>`)
	})
	mux.HandleFunc("/items", func(w http.ResponseWriter, r *http.Request) {
		ws.record(r)
		if d, err := time.ParseDuration(r.URL.Query().Get("slowFor")); err == nil && r.URL.Query().Get("object[]") == r.URL.Query().Get("slowID") {
			time.Sleep(d)
		}
		for _, id := range r.URL.Query()["object[]"] {
			fmt.Fprintf(w, `<article data-ident="%s"><h2>Event %s</h2><p class="info">%s / 19:00 Uhr / Saal</p></article>`, id, id, day)
		}
	})
	mux.HandleFunc("/detail/", func(w http.ResponseWriter, r *http.Request) {
		ws.record(r)
		id := strings.TrimPrefix(r.URL.Path, "/detail/")
		fmt.Fprintf(w, `<article data-ident="d%s"><h2>Detail %s</h2><p class="info">%s / 10:00 Uhr / Hof</p></article>`, id, id, day)
	})
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		ws.record(r)
		fmt.Fprint(w, `{"data": [{"id": 21063490}, {"id": 21063491}, {"id": 21063490}]}`)
	})
	ws.Server = httptest.NewServer(mux)
	t.Cleanup(ws.Close)
	return ws
}

func (ws *widgetServer) record(r *http.Request) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	ws.requests = append(ws.requests, r.URL.RequestURI())
	ws.times = append(ws.times, time.Now())
}

const widgetItemFields = `
  "itemSelector": "article[data-ident]",
  "extract": {
    "id": { "attr": "data-ident" },
    "title": "h2",
    "date": { "selector": "p.info", "regex": "^(\\d{2}\\.\\d{2}\\.\\d{4})" },
    "start": { "selector": "p.info", "regex": "/ (\\d{1,2}:\\d{2})" }
  },
  "mapping": {
    "sourceId": { "path": "id" },
    "title": { "path": "title" },
    "start": { "template": "{date} {start}", "format": "02.01.2006 15:04" }
  }`

func stepConfig(t *testing.T, src string) config.SourceConfig {
	t.Helper()
	var cfg config.SourceConfig
	if err := json.Unmarshal([]byte(src), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Name = "steps-test"
	return cfg
}

func titles(t *testing.T, cfg config.SourceConfig) []string {
	t.Helper()
	if !usesSteps(&cfg) {
		t.Fatal("config does not use steps")
	}
	evs, err := newStepSource(cfg, newTypedSource).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(evs))
	for i := range evs {
		out = append(out, evs[i].Title)
	}
	return out
}

func TestStepsCollectIDsAndBatch(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	cfg := stepConfig(t, `{
  "type": "html",
  "daysAhead": 10,
  "steps": [{
    "url": "`+ws.URL+`/list?from={today}&to={until}",
    "collect": { "ids": { "selector": "[data-idents]", "attr": "data-idents", "split": "," } }
  }],
  "url": "`+ws.URL+`/items?layout=list",
  "forEach": { "var": "ids", "param": "object[]", "batch": 2 },`+widgetItemFields+`
}`)

	// Act
	got := titles(t, cfg)

	// Assert
	if want := "Event ev_1,Event ev_2,Event ev_3"; strings.Join(got, ",") != want {
		t.Errorf("titles = %v, want %s", got, want)
	}
	now := time.Now().In(model.Local) // the instance's day, as baseVars uses
	today := now.Format("2006-01-02")
	until := now.AddDate(0, 0, 10).Format("2006-01-02")
	want := []string{
		"/list?from=" + today + "&to=" + until,
		"/items?layout=list&object%5B%5D=ev_1&object%5B%5D=ev_2",
		"/items?layout=list&object%5B%5D=ev_3",
	}
	if strings.Join(ws.requests, " ") != strings.Join(want, " ") {
		t.Errorf("requests = %v, want %v", ws.requests, want)
	}
}

func TestStepsForEachItemURLAndMaxRequests(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	cfg := stepConfig(t, `{
  "type": "html",
  "steps": [{
    "url": "`+ws.URL+`/list",
    "collect": { "links": { "selector": "a.more", "attr": "href" } }
  }],
  "url": "{item}",
  "forEach": { "var": "links" },
  "maxRequests": 2,`+widgetItemFields+`
}`)

	// Act
	got := titles(t, cfg)

	// Assert
	if want := "Detail 1,Detail 2"; strings.Join(got, ",") != want {
		t.Errorf("titles = %v, want %s (relative links resolved, third skipped)", got, want)
	}
}

func TestStepsJSONCollectKeepsLargeIDs(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	cfg := stepConfig(t, `{
  "type": "html",
  "steps": [{
    "type": "json",
    "url": "`+ws.URL+`/index.json",
    "collect": { "ids": { "path": "data.*.id", "regex": "(\\d+)" } }
  }],
  "url": "`+ws.URL+`/items?x=1&id={ids}",
  "forEach": { "var": "ids", "param": "object[]", "batch": 10 },`+widgetItemFields+`
}`)

	// Act
	got := titles(t, cfg)

	// Assert
	if want := "Event 21063490,Event 21063491"; strings.Join(got, ",") != want {
		t.Errorf("titles = %v, want %s", got, want)
	}
	if last := ws.requests[len(ws.requests)-1]; !strings.Contains(last, "id=21063490&object%5B%5D=21063490&object%5B%5D=21063491") {
		t.Errorf("request = %s, want {ids} expanded to the first value plus both ids as params", last)
	}
}

func TestStepsErrors(t *testing.T) {
	ws := newWidgetServer(t)
	cases := map[string]struct {
		src  string
		want string
	}{
		"collect finds nothing": {
			`{"type": "html", "steps": [{"url": "` + ws.URL + `/list", "collect": {"ids": {"selector": ".missing", "attr": "data-x"}}}],
			  "url": "` + ws.URL + `/items", "forEach": {"var": "ids", "param": "o"},` + widgetItemFields + `}`,
			`step 1: collect "ids" found nothing`,
		},
		"unknown placeholder": {
			`{"type": "html", "url": "` + ws.URL + `/items?from={todya}",` + widgetItemFields + `}`,
			"unknown placeholder {todya}",
		},
		"forEach without variable": {
			`{"type": "html", "url": "` + ws.URL + `/items", "forEach": {"var": "ids", "param": "o"},` + widgetItemFields + `}`,
			`no variable "ids"`,
		},
		"forEach without param or item": {
			`{"type": "html", "steps": [{"url": "` + ws.URL + `/list", "collect": {"ids": {"selector": "[data-idents]", "attr": "data-idents"}}}],
			  "url": "` + ws.URL + `/items", "forEach": {"var": "ids"},` + widgetItemFields + `}`,
			"needs {item}",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			cfg := stepConfig(t, tc.src)

			// Act
			_, err := newStepSource(cfg, newTypedSource).Fetch(context.Background())

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestSourceTimeout(t *testing.T) {
	for seconds, want := range map[int]time.Duration{
		0:    defaultSourceTimeout,
		-5:   defaultSourceTimeout,
		90:   90 * time.Second,
		3600: maxSourceTimeout,
	} {
		if got := sourceTimeout(seconds); got != want {
			t.Errorf("sourceTimeout(%d) = %s, want %s", seconds, got, want)
		}
	}
}

func TestUsesSteps(t *testing.T) {
	plain := config.SourceConfig{Type: "html", URL: "https://example.org/list?x=1"}
	if usesSteps(&plain) {
		t.Error("plain source must not use steps")
	}
	dated := config.SourceConfig{Type: "ical", URL: "https://example.org/feed.ics?from={today}"}
	if !usesSteps(&dated) {
		t.Error("{today} in the url needs the step source")
	}
}

const pacedWidgetConfig = `{
  "type": "html",
  "steps": [{
    "url": "%s/list",
    "collect": { "ids": { "selector": "[data-idents]", "attr": "data-idents", "split": "," } }
  }],
  "url": "%s/items?%s",
  "forEach": { "var": "ids", "param": "object[]", "batch": 1 },` + widgetItemFields + `
}`

func TestStepsRequestDelaySpacesRequests(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	s := newStepSource(stepConfig(t, fmt.Sprintf(pacedWidgetConfig, ws.URL, ws.URL, "x=1")), newTypedSource)
	s.delay = 80 * time.Millisecond

	// Act
	evs, err := s.Fetch(context.Background())

	// Assert
	if err != nil || len(evs) != 3 {
		t.Fatalf("got %d events, err %v; want 3 events", len(evs), err)
	}
	if len(ws.times) != 4 {
		t.Fatalf("requests = %v, want the list and three item requests", ws.requests)
	}
	for i := 1; i < len(ws.times); i++ {
		if gap := ws.times[i].Sub(ws.times[i-1]); gap < s.delay-10*time.Millisecond {
			t.Errorf("request %d started %s after the previous one, want at least %s", i+1, gap, s.delay)
		}
	}
}

func TestStepsRequestTimeoutAppliesPerRequest(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	s := newStepSource(stepConfig(t, fmt.Sprintf(pacedWidgetConfig, ws.URL, ws.URL, "slowFor=500ms&slowID=ev_2")), newTypedSource)
	s.delay = time.Millisecond
	s.requestTimeout = 150 * time.Millisecond

	// Act
	got, err := s.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("err = %v, want the other batches kept", err)
	}
	var names []string
	for _, e := range got {
		names = append(names, e.Title)
	}
	if want := "Event ev_1,Event ev_3"; strings.Join(names, ",") != want {
		t.Errorf("titles = %v, want %s (slow batch timed out on its own)", names, want)
	}
}

func TestStepsRequestDelayStopsWhenContextEnds(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	s := newStepSource(stepConfig(t, fmt.Sprintf(pacedWidgetConfig, ws.URL, ws.URL, "x=1")), newTypedSource)
	s.delay = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()

	// Act
	_, err := s.Fetch(ctx)

	// Assert
	if err == nil {
		t.Error("err = nil, want the time limit reported")
	}
	if took := time.Since(started); took > time.Second {
		t.Errorf("Fetch took %s, want it to stop waiting when the context ends", took)
	}
}

func TestNewStepSourcePacing(t *testing.T) {
	paced := newStepSource(config.SourceConfig{RequestDelaySeconds: 5, TimeoutSeconds: 30}, newTypedSource)
	if paced.delay != 5*time.Second || paced.requestTimeout != 30*time.Second {
		t.Errorf("delay %s, request timeout %s; want 5s and 30s", paced.delay, paced.requestTimeout)
	}
	plain := newStepSource(config.SourceConfig{TimeoutSeconds: 30}, newTypedSource)
	if plain.delay != 0 || plain.requestTimeout != 0 {
		t.Errorf("without requestDelaySeconds: delay %s, request timeout %s; want none", plain.delay, plain.requestTimeout)
	}
}

func TestAllRunsPacedSourcesLast(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	files := map[string]string{
		"a-paced.json": `{"type": "html", "url": "https://example.org/items", "requestDelaySeconds": 5,
		  "steps": [{"url": "https://example.org/list", "collect": {"ids": {"selector": "[data-id]", "attr": "data-id"}}}],
		  "forEach": {"var": "ids", "param": "id"}}`,
		"b-plain.json": `{"type": "rss", "url": "https://example.org/feed"}`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Act
	all := All(dir, filepath.Join(dir, "inbox"), filepath.Join(dir, "holidays.json"))

	// Assert
	var names []string
	for _, s := range all {
		names = append(names, s.Name())
	}
	if want := "b-plain,inbox,a-paced"; strings.Join(names, ",") != want {
		t.Errorf("order = %v, want %s", names, want)
	}
}

func TestWindowMonths(t *testing.T) {
	cases := map[string]struct {
		today     string
		daysAhead int
		want      string
	}{
		"short window inside one month":    {"2027-01-03", 5, "2027-01"},
		"window ends on the first":         {"2027-01-31", 1, "2027-01,2027-02"},
		"across the year boundary":         {"2026-12-20", 45, "2026-12,2027-01,2027-02"},
		"leap February":                    {"2028-02-28", 2, "2028-02,2028-03"},
		"default window without daysAhead": {"2026-12-14", 0, "2026-12,2027-01"},
		"a year ahead":                     {"2026-12-14", 365, "2026-12,2027-01,2027-02,2027-03,2027-04,2027-05,2027-06,2027-07,2027-08,2027-09,2027-10,2027-11,2027-12"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			now, err := time.ParseInLocation("2006-01-02 15:04", tc.today+" 23:30", model.Local)
			if err != nil {
				t.Fatal(err)
			}

			// Act
			got := baseVars(tc.daysAhead, now)[monthsVar]

			// Assert
			if strings.Join(got, ",") != tc.want {
				t.Errorf("months = %v, want %s", got, tc.want)
			}
		})
	}
}

func TestMainURLsMonths(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, model.Local)
	cases := map[string]struct {
		url     string
		forEach config.ForEach
		want    string
		wantErr string
	}{
		"year and month": {
			url:     "https://example.org/feed/?yr={year}&month={month}",
			forEach: config.ForEach{Var: "months"},
			want:    "https://example.org/feed/?yr=2026&month=12 https://example.org/feed/?yr=2027&month=1",
		},
		"zero-padded month in the path": {
			url:     "https://example.org/programm/{year}/{month2}",
			forEach: config.ForEach{Var: "months"},
			want:    "https://example.org/programm/2026/12 https://example.org/programm/2027/01",
		},
		"item is YYYY-MM": {
			url:     "https://example.org/feed?m={item}&from={today}",
			forEach: config.ForEach{Var: "months"},
			want:    "https://example.org/feed?m=2026-12&from=2026-12-20 https://example.org/feed?m=2027-01&from=2026-12-20",
		},
		"as query parameter": {
			url:     "https://example.org/feed",
			forEach: config.ForEach{Var: "months", Param: "m"},
			want:    "https://example.org/feed?m=2026-12 https://example.org/feed?m=2027-01",
		},
		"no month placeholder": {
			url:     "https://example.org/feed",
			forEach: config.ForEach{Var: "months"},
			wantErr: "needs {year} or {item}",
		},
		"year without forEach months": {
			url:     "https://example.org/feed?yr={year}",
			wantErr: `need "forEach": {"var": "months"}`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			cfg := config.SourceConfig{URL: tc.url, DaysAhead: 20}
			if tc.forEach.Var != "" {
				cfg.ForEach = &tc.forEach
			}

			// Act
			got, err := mainURLs(&cfg, baseVars(cfg.DaysAhead, now))

			// Assert
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(got, " ") != tc.want {
				t.Errorf("urls = %v, want %s", got, tc.want)
			}
		})
	}
}

func TestMonthVarsRejectsOtherValues(t *testing.T) {
	for _, item := range []string{"2027-13", "2027-1-01", "next", ""} {
		t.Run(item, func(t *testing.T) {
			// Act
			_, err := monthVars(nil, item)

			// Assert
			if err == nil {
				t.Errorf("monthVars(%q) gave no error", item)
			}
		})
	}
}

func TestDropSeen(t *testing.T) {
	ev := func(id, date, start, title string) model.Event {
		return model.Event{Source: model.SourceRef{SourceID: id}, Date: date, StartTime: start, Title: title}
	}
	cases := map[string]struct {
		pages     [][]model.Event
		byContent bool
		want      int
	}{
		"same source id in two pages": {
			[][]model.Event{{ev("a", "2027-01-31", "20:00", "A")}, {ev("a", "2027-01-31", "20:00", "A"), ev("b", "2027-02-02", "", "B")}},
			false, 2,
		},
		"without ids, same date, time and title": {
			[][]model.Event{{ev("", "2027-01-31", "20:00", "A")}, {ev("", "2027-01-31", "20:00", "A")}},
			false, 1,
		},
		"without ids, other start time": {
			[][]model.Event{{ev("", "2027-01-31", "20:00", "A")}, {ev("", "2027-01-31", "21:00", "A")}},
			false, 2,
		},
		"an id never matches a derived key": {
			[][]model.Event{{ev("2027-01-31|20:00|A|", "x", "", "")}, {ev("", "2027-01-31", "20:00", "A")}},
			false, 2,
		},
		"other id, same content, ids only": {
			[][]model.Event{{ev("a", "2027-02-04", "19:00", "A")}, {ev("b", "2027-02-04", "19:00", "A")}},
			false, 2,
		},
		"other id, same content in a later page": {
			[][]model.Event{{ev("a", "2027-02-04", "19:00", "A")}, {ev("b", "2027-02-04", "19:00", "A")}, {ev("c", "2027-02-04", "19:00", "A")}},
			true, 1,
		},
		"other id, same content in the same page": {
			[][]model.Event{{ev("a", "2027-02-04", "19:00", "A"), ev("b", "2027-02-04", "19:00", "A")}},
			true, 2,
		},
		"other id, other start time": {
			[][]model.Event{{ev("a", "2027-02-04", "19:00", "A")}, {ev("b", "2027-02-04", "20:00", "A")}},
			true, 2,
		},
		"with and without id, same content in a later page": {
			[][]model.Event{{ev("a", "2027-02-04", "19:00", "A")}, {ev("", "2027-02-04", "19:00", "A")}},
			true, 1,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			seen := map[string]bool{}
			var got []model.Event

			// Act
			for _, page := range tc.pages {
				got = append(got, dropSeen(page, seen, tc.byContent)...)
			}

			// Assert
			if len(got) != tc.want {
				t.Errorf("got %d events, want %d: %v", len(got), tc.want, got)
			}
		})
	}
}

func TestStepsMonthPagedICal(t *testing.T) {
	// Arrange: a My Calendar-like export that returns one month per
	// request; a daily series shows up in every month page.
	var mu sync.Mutex
	var requests []string
	tomorrow := time.Now().In(model.Local).AddDate(0, 0, 1).Format("20060102")
	mux := http.NewServeMux()
	mux.HandleFunc("/feed/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.RequestURI())
		mu.Unlock()
		q := r.URL.Query()
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, cal(
			"BEGIN:VEVENT\r\nUID:series@example.org\r\nDTSTART;TZID=Europe/Berlin:"+tomorrow+"T180000\r\nRRULE:FREQ=DAILY;COUNT=3\r\nSUMMARY:Serie\r\nEND:VEVENT\r\n",
			"BEGIN:VEVENT\r\nUID:month-"+q.Get("yr")+"-"+q.Get("month")+"@example.org\r\nDTSTART;TZID=Europe/Berlin:"+tomorrow+"T100000\r\nSUMMARY:Monat "+q.Get("yr")+"-"+q.Get("month")+"\r\nEND:VEVENT\r\n",
		))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cfg := stepConfig(t, `{
  "type": "ical",
  "url": "`+srv.URL+`/feed/?yr={year}&month={month}",
  "daysAhead": 70,
  "forEach": { "var": "months" }
}`)
	months := windowMonths(time.Now().In(model.Local), time.Now().In(model.Local).AddDate(0, 0, 70))

	// Act
	got := titles(t, cfg)

	// Assert
	var wantRequests []string
	monthTitles := 0
	for _, m := range months {
		y, mm, _ := strings.Cut(m, "-")
		wantRequests = append(wantRequests, "/feed/?yr="+y+"&month="+strings.TrimPrefix(mm, "0"))
	}
	if strings.Join(requests, " ") != strings.Join(wantRequests, " ") {
		t.Errorf("requests = %v, want %v", requests, wantRequests)
	}
	series := 0
	for _, title := range got {
		switch {
		case title == "Serie":
			series++
		case strings.HasPrefix(title, "Monat "):
			monthTitles++
		}
	}
	if series != 3 || monthTitles != len(months) {
		t.Errorf("got %d series and %d month events (%v), want 3 and %d", series, monthTitles, got, len(months))
	}
}

func TestStepsMonthPagedICalNewUIDPerMonth(t *testing.T) {
	// Arrange: like WordPress My Calendar, every month page lists a
	// weekly series under another UID, starting at that month's first
	// date and with the same RRULE.
	loc := model.Local
	now := time.Now().In(loc)
	first := time.Date(now.Year(), now.Month(), now.Day(), 19, 0, 0, 0, loc).AddDate(0, 0, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/feed/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		yr, _ := strconv.Atoi(q.Get("yr"))
		mo, _ := strconv.Atoi(q.Get("month"))
		start := first
		for start.Year() < yr || (start.Year() == yr && int(start.Month()) < mo) {
			start = start.AddDate(0, 0, 7)
		}
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, cal(
			"BEGIN:VEVENT\r\nUID:"+q.Get("yr")+q.Get("month")+"-97\r\nDTSTART;TZID=Europe/Berlin:"+start.Format("20060102T150405")+"\r\nRRULE:FREQ=WEEKLY\r\nSUMMARY:Treff\r\nEND:VEVENT\r\n",
		))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cfg := stepConfig(t, `{
  "type": "ical",
  "url": "`+srv.URL+`/feed/?yr={year}&month={month}",
  "daysAhead": 70,
  "forEach": { "var": "months" }
}`)

	// Act
	events, err := newStepSource(cfg, newTypedSource).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// Assert: each date once, and the series reaches past the first month.
	dates := map[string]int{}
	for _, e := range events {
		dates[e.Date]++
	}
	for d, n := range dates {
		if n != 1 {
			t.Errorf("%s: %d events, want 1", d, n)
		}
	}
	if len(dates) < 9 {
		t.Errorf("got %d dates (%v), want at least 9 weekly dates in 70 days", len(dates), dates)
	}
}

func TestStepsMonthsRespectsMaxRequests(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	cfg := stepConfig(t, `{
  "type": "html",
  "url": "`+ws.URL+`/items?object[]=m{year}{month2}",
  "daysAhead": 365,
  "maxRequests": 2,
  "forEach": { "var": "months" },`+widgetItemFields+`
}`)

	// Act
	got := titles(t, cfg)

	// Assert
	if len(ws.requests) != 2 || len(got) != 2 {
		t.Errorf("requests = %v, titles = %v, want 2 of each", ws.requests, got)
	}
}

func TestStepsCollectMonthsIsRefused(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	cfg := stepConfig(t, `{"type": "html", "steps": [{"url": "`+ws.URL+`/list", "collect": {"months": {"selector": "a"}}}],
  "url": "`+ws.URL+`/items?object[]={year}", "forEach": {"var": "months"},`+widgetItemFields+`}`)

	// Act
	_, err := newStepSource(cfg, newTypedSource).Fetch(context.Background())

	// Assert
	if err == nil || !strings.Contains(err.Error(), "built in") {
		t.Errorf("err = %v, want the built-in name refused", err)
	}
}
