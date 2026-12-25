package sources

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/mapping"
	"openlitfass/backend/internal/model"
)

func readSeed(f *testing.F, path string) string {
	f.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}
	return string(b)
}

func checkDate(t *testing.T, what, date string) {
	t.Helper()
	if _, err := time.Parse("2006-01-02", date); err != nil {
		t.Errorf("%s: date %q is not YYYY-MM-DD", what, date)
	}
}

// FuzzParseICal feeds arbitrary calendar files (folding, RRULE, EXDATE,
// RECURRENCE-ID, DURATION, time zones) to the iCalendar parser. Every
// event must fall into the fetch window.
func FuzzParseICal(f *testing.F) {
	f.Add(readSeed(f, "testdata/events-manager.ics"), "")
	f.Add(brokenExport, "Europe/Berlin")
	f.Add(cal("BEGIN:VEVENT\r\nUID:r\r\nDTSTART;TZID=Europe/Berlin:20261201T190000\r\nDURATION:PT2H\r\nRRULE:FREQ=WEEKLY;BYDAY=MO,TH;COUNT=10\r\nEXDATE;TZID=Europe/Berlin:20261203T190000\r\nSUMMARY:Chor\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:r\r\nRECURRENCE-ID;TZID=Europe/Berlin:20261207T190000\r\nDTSTART;TZID=Europe/Berlin:20261207T200000\r\nSUMMARY:Chor später\r\nEND:VEVENT\r\n"), "")
	f.Add(cal("BEGIN:VEVENT\r\nDTSTART;VALUE=DATE:20261201\r\nDTEND;VALUE=DATE:20261224\r\nSUMMARY:Ausstellung\r\nLOCATION:Galerie\\, Raum 2\r\nATTACH;FMTTYPE=image/jpeg:https://x.example/a.jpg\r\nEND:VEVENT\r\n"), "UTC")
	f.Add(cal("BEGIN:VEVENT\r\nDTSTART:20261201T100000Z\r\nRRULE:FREQ=DAILY;INTERVAL=2;UNTIL=20261231\r\nDURATION:-P1W2DT3H4M5S\r\nSUMMARY:x\r\nBEGIN:VALARM\r\nEND:VALARM\r\nEND:VEVENT\r\n"), "+01:00")
	f.Add(cal("BEGIN:VEVENT\r\nUID:m\r\nDTSTART;TZID=Europe/Berlin:20261212T140000\r\nRRULE:FREQ=MONTHLY;INTERVAL=2;BYDAY=2SA,-1FR\r\nEXDATE;TZID=Europe/Berlin:20261225T140000\r\nSUMMARY:Monatlich\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:n\r\nDTSTART:20261231T100000Z\r\nRRULE:FREQ=MONTHLY;BYMONTHDAY=31,-1;COUNT=5\r\nSUMMARY:Monatsende\r\nEND:VEVENT\r\n"), "")
	f.Add(cal("BEGIN:VEVENT\r\nDTSTART:20261201T100000Z\r\nRRULE:FREQ=WEEKLY;INTERVAL=9223372036854775807\r\nSUMMARY:x\r\nEND:VEVENT\r\n"), "")
	from, to := icalWindow("2026-12-01", 90)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, testLoc)
	fromDay, toDay := from.Format("2006-01-02"), to.Format("2006-01-02")
	f.Fuzz(func(t *testing.T, body, utcAs string) {
		evs, err := parseICal(body, config.Source{Name: "fuzz", ICalUTCAs: utcAs}, from, to, fixedClock(now), 0, nil, nil)
		if err != nil {
			return
		}
		for _, e := range evs {
			checkDate(t, "ical", e.Date)
			if e.Date < fromDay || e.Date >= toDay {
				t.Errorf("event on %s outside the window %s..%s", e.Date, fromDay, toDay)
			}
		}
	})
}

// FuzzInstanceEvents feeds arbitrary events.json and places.json files of
// another instance to the openlitfass source.
func FuzzInstanceEvents(f *testing.F) {
	f.Add(`{"format":1,"events":[{"id":"own","title":"Own","date":"2030-05-01","startTime":"18:00","endTime":"20:00","location":{"name":"A","lat":52.1,"lng":13.1},"placeId":"bib","category":"Kultur","categories":["Musik","Kultur"]},{"id":"x","title":"Weg","date":"2030-05-01","imported":true}]}`,
		`{"places":[{"id":"bib","lat":52.553,"lon":13.462},{"id":"bad","lat":120,"lon":13}]}`)
	f.Add(`{"format":2,"events":[]}`, `<html>`)
	f.Add(`[1,2,3]`, `{"places":null}`)
	f.Fuzz(func(t *testing.T, body, places string) {
		site := remoteSite{BaseURL: "https://n.example/", Timezone: "Europe/London", placeGeo: parsePlaceGeo([]byte(places), "fuzz", nil)}
		evs, err := parseInstanceEvents([]byte(body), config.Source{Name: "fuzz"}, site, Run{Clock: testClock})
		if err != nil {
			return
		}
		for _, e := range evs {
			if !e.Imported || e.ID != "" || e.Source.Name != "fuzz" {
				t.Errorf("event not taken over: %+v", e)
			}
		}
	})
}

// FuzzParseHTMLEvents runs the jEvents example source against arbitrary
// pages, as a changed or hostile site would serve them.
func FuzzParseHTMLEvents(f *testing.F) {
	var cfg config.Source
	if err := json.Unmarshal([]byte(jeventsSource), &cfg); err != nil {
		f.Fatal(err)
	}
	cfg.Name = "fuzz"
	f.Add(readSeed(f, "testdata/jevents-list.html"))
	f.Add(`<div id="jevents_body"><div class="schatten"><div class="headline"><h2>x</h2><p>a</p><p>18:00 - 1:00</p></div></div></div>`)
	f.Add(`<div id="jevents_body"><div class="schatten">`)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, testLoc)
	f.Fuzz(func(t *testing.T, body string) {
		evs, err := parseHTMLEvents(body, cfg, fixedClock(now), 0, nil)
		if err != nil {
			return
		}
		for _, e := range evs {
			if strings.ContainsAny(e.Title, "\n\r") {
				t.Errorf("title with line break: %q", e.Title)
			}
			if e.Date != "" {
				checkDate(t, "html", e.Date)
			}
		}
	})
}

// FuzzCollectHTML runs a step's collect rule (selector, attribute, regex,
// split) against arbitrary pages.
func FuzzCollectHTML(f *testing.F) {
	f.Add(`<ul><li><a href="/e/1?x=a,b">1</a></li><li><a href="https://o.example/2">2</a></li></ul>`, "li a", "href", `/e/(\d+)`, ",")
	f.Add(`<select><option value="7">Musik</option><option value="7">Musik</option></select>`, "option", "value", "", "")
	f.Add(`<p>a, b,, c</p>`, "p", "", "", ",")
	f.Fuzz(func(t *testing.T, body, selector, attr, regex, split string) {
		rules := map[string]config.CollectRule{"v": {Selector: selector, Attr: attr, Regex: regex, Split: split}}
		out, err := collectHTML([]byte(body), "https://step.example/list/", rules)
		if err != nil {
			return
		}
		checkCollected(t, out["v"])
	})
}

// FuzzCollectJSON runs a step's collect rule (dot-path with "*") against
// arbitrary JSON.
func FuzzCollectJSON(f *testing.F) {
	f.Add(`{"data":[{"id":21063490},{"id":"x"},{"id":null}]}`, "data.*.id", "", "")
	f.Add(`{"cats":"1,2,3"}`, "cats", `\d`, ",")
	f.Add(`[[1,2],[3]]`, "*.*", "", "")
	f.Add(`{"a":{"0":{"b":true}}}`, "a.0.b", "", "")
	f.Fuzz(func(t *testing.T, body, path, regex, split string) {
		rules := map[string]config.CollectRule{"v": {Path: path, Regex: regex, Split: split}}
		out, err := collectJSON([]byte(body), rules)
		if err != nil {
			return
		}
		checkCollected(t, out["v"])
	})
}

func checkCollected(t *testing.T, vals []string) {
	t.Helper()
	seen := map[string]bool{}
	for _, v := range vals {
		if v == "" || v != strings.TrimSpace(v) || seen[v] {
			t.Errorf("collected value %q empty, untrimmed or duplicate", v)
		}
		seen[v] = true
	}
}

// FuzzExpandURL inserts collected (untrusted) values into a step URL.
func FuzzExpandURL(f *testing.F) {
	f.Add("https://x.example/api?cat={cat}&from={today}", "Musik & Theater")
	f.Add("{item}", "https://x.example/e/1")
	f.Add("https://x.example/{item}/{missing}", "a/b?c")
	f.Add("{{item}}", "}")
	f.Fuzz(func(_ *testing.T, tmpl, value string) {
		vars := map[string][]string{"cat": {value}, "today": {"2026-12-03"}}
		_, _ = expandURL(tmpl, vars, &value)
	})
}

// FuzzInboxEvent decodes arbitrary inbox submissions, with and without
// "repeat".
func FuzzInboxEvent(f *testing.F) {
	f.Add(`{"title":"Flohmarkt","date":"2026-12-05","startTime":"10:00","location":{"name":"Hof"},"price":{"free":false,"amount":2.5}}`)
	f.Add(`{"title":"Kaffee","repeat":{"weekdays":["sa","so"],"from":"2026-11-01","until":"2027-03-31","dates":["2026-12-25","easter+1"],"except":["2026-11-29"],"daysAhead":14}}`)
	f.Add(`{"title":"Markt","repeat":{"weekdays":["mi"],"from":"04-01","until":"10-31","dates":["*-01"]}}`)
	f.Add(`{"title":" ","date":"2026-02-30"}`)
	f.Add(`{"title":"x","date":"2026-12-05","price":{}}`)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, testLoc)
	f.Fuzz(func(t *testing.T, data string) {
		var wrap struct {
			Repeat *inboxRepeat `json:"repeat"`
		}
		if err := json.Unmarshal([]byte(data), &wrap); err != nil {
			return
		}
		parse := parseInboxEvent
		if wrap.Repeat != nil {
			parse = parseInboxTemplate
		}
		ev, err := parse([]byte(data), "inbox/fuzz.json", now)
		if err != nil {
			return
		}
		if strings.TrimSpace(ev.Title) == "" {
			t.Errorf("accepted an event without title")
		}
		if wrap.Repeat == nil {
			checkDate(t, "inbox", ev.Date)
			return
		}
		dates, last, err := wrap.Repeat.occurrences("2026-12-03", nil)
		if err != nil {
			return
		}
		checkDate(t, "inbox last", last)
		for _, d := range dates {
			checkDate(t, "inbox repeat", d)
		}
	})
}

// FuzzWCS covers the helpers that read the WCS plugin's JSON fields.
func FuzzWCS(f *testing.F) {
	f.Add("2026-12-04T18:30:00+00:00", "<!-- wp:paragraph --><p>Yoga &amp; mehr</p><!-- /wp:paragraph -->")
	f.Add("2026-12-04", "<p")
	f.Add("2026-13-45T25:61:61Z", "&#x1F600;<br/>")
	f.Fuzz(func(t *testing.T, ts, excerpt string) {
		if tm, err := parseWCSLocal(ts, testLoc); err == nil {
			date, _ := model.LocalParts(tm, testLoc)
			checkDate(t, "wcs", date)
		}
		body, err := json.Marshal([]map[string]string{{"title": "Kurs", "start": ts, "excerpt": excerpt}})
		if err != nil {
			t.Skip()
		}
		events, err := parseWCS(body, config.Source{Name: "wcs"}, fixedClock(time.Date(2026, 12, 3, 12, 0, 0, 0, testLoc)), 0)
		if err != nil {
			t.Fatalf("parseWCS(%s): %v", body, err)
		}
		for _, ev := range events {
			if got := ev.Description; got != strings.TrimSpace(got) || strings.Contains(got, "  ") {
				t.Errorf("description of %q = %q: untrimmed or double space", excerpt, got)
			}
		}
	})
}

// FuzzParseRSS feeds arbitrary feeds to the RSS parser. A feed is
// untrusted remote input: it may fail, but never panic or return events
// whose date is not YYYY-MM-DD.
func FuzzParseRSS(f *testing.F) {
	f.Add(`<?xml version="1.0"?><rss version="2.0" xmlns:media="http://search.yahoo.com/mrss/"><channel>
<item><title>Mit Bild</title><pubDate>Tue, 01 Dec 2026 19:00:00 +0100</pubDate>
<enclosure url="https://musterstadt.test/e.jpg" type="image/jpeg" length="1"/>
<media:content url="https://musterstadt.test/m.jpg" medium="image"/></item></channel></rss>`)
	f.Add(`<rss><channel><item><title>A</title><title>B</title><pubDate>x</pubDate></item><item/></channel></rss>`)
	f.Add(`<rss><channel><item><title><![CDATA[<b>x</b>]]></title><a:b xmlns:a="u"><c/></a:b></item></channel></rss>`)
	f.Add(`not xml`)
	m := mapping.Rules{
		Title: mapping.FieldRule{Path: "title"},
		Start: mapping.FieldRule{Path: "pubdate", Format: "RFC1123Z"},
		Image: mapping.FieldRule{Path: "enclosure@url"},
	}
	cfg := config.Source{Name: "fuzz", Mapping: &m}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, body string) {
		events, err := parseRSS([]byte(body), cfg, fixedClock(now), 0, nil)
		if err != nil {
			return
		}
		for _, e := range events {
			if e.Date != "" {
				checkDate(t, "rss event", e.Date)
			}
		}
	})
}
