package site

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPeriodsOfSplitsAtWeeksAndWeekends(t *testing.T) {
	// Arrange: the last days of 2030 are in week 1 of 2031, those at the start
	// of 2027 in week 53 of 2026.
	events := []staticEvent{}
	for _, date := range []string{"2026-12-31", "2027-01-03", "2027-01-04", "2030-12-28", "2030-12-31", "2031-01-05", "soon"} {
		e := staticEvent{}
		e.Date = date
		events = append(events, e)
	}

	// Act
	all := periodsOf(events)

	// Assert
	paths := func(list []period) []string {
		var p []string
		for _, l := range list {
			p = append(p, l.path)
		}
		return p
	}
	for _, tt := range []struct {
		kind string
		got  []period
		want []string
	}{
		{"days", all.days, []string{"2026-12-31/", "2027-01-03/", "2027-01-04/", "2030-12-28/", "2030-12-31/", "2031-01-05/"}},
		{"weeks", all.weeks, []string{"2026-W53/", "2027-W01/", "2030-W52/", "2031-W01/"}},
		{"weekends", all.weekends, []string{"2026-W53/weekend/", "2030-W52/weekend/", "2031-W01/weekend/"}},
	} {
		if got := paths(tt.got); !slices.Equal(got, tt.want) {
			t.Errorf("%s = %v, want %v", tt.kind, got, tt.want)
		}
	}
	if n := len(all.weeks[0].events); n != 2 {
		t.Errorf("week 53 has %d events, want 2", n)
	}
	if from, to := all.weeks[0].from.Format(isoDay), all.weeks[0].to.Format(isoDay); from != "2026-12-28" || to != "2027-01-03" {
		t.Errorf("week 53 is %s to %s", from, to)
	}
}

func TestDayPagesStepOverGaps(t *testing.T) {
	out := buildEvents(t, "periods.json", "en")

	requireContains(t, out, "events/2030-06-15/index.html", "Events on Saturday, 15 June 2030</h1>", "Samstag",
		`<link rel="canonical" href="https://musterstadt.test/events/2030-06-15/">`,
		`href="../2030-06-14/" rel="prev"`, `href="../2030-06-23/" rel="next"`,
		`href="../../events/sa-1.html"`, `href="../../events/#2030-06-15"`)
	requireLacks(t, out, "events/2030-06-15/index.html", "Freitag</h3>", "chip-links--days")
	requireLacks(t, out, "events/2030-06-14/index.html", `rel="prev"`)
	requireContains(t, out, "events/2030-07-01/index.html", `href="../2030-06-23/" rel="prev"`, `href="../2030-12-31/" rel="next"`)
	requireContains(t, out, "events/2030-12-31/index.html", `href="../2031-01-04/" rel="next"`)
	requireMissing(t, out, "events/2030-06-16")
}

func TestWeekAndWeekendPagesStepOverGaps(t *testing.T) {
	out := buildEvents(t, "periods.json", "en")

	requireContains(t, out, "events/2030-W24/index.html", "Events in week 24: 10 June – 16 June 2030</h1>",
		`<a href="../../events/2030-06-14/">Friday, 14 June 2030</a>`, `id="2030-06-15"`,
		`href="../2030-W25/" rel="next"`, `href="../../period/#2030-06-14/3"`)
	requireLacks(t, out, "events/2030-W24/index.html", `rel="prev"`)
	// From week 27 the next one with events is the first of the next year.
	requireContains(t, out, "events/2030-W27/index.html", `href="../2030-W25/" rel="prev"`, `href="../2031-W01/" rel="next"`)
	requireContains(t, out, "events/2031-W01/index.html", "Events in week 1: 30 December 2030 – 5 January 2031</h1>",
		"Silvester", "Neujahrswochenende")

	requireContains(t, out, "events/2030-W25/weekend/index.html", "Events at the weekend: 22 June – 23 June 2030</h1>",
		`href="../../2030-W24/weekend/" rel="prev"`, `href="../../2031-W01/weekend/" rel="next"`,
		`href="../../../weekend/#2030-06-23"`, "Sonntag danach")
	requireContains(t, out, "events/2031-W01/weekend/index.html", "Neujahrswochenende")
	requireLacks(t, out, "events/2031-W01/weekend/index.html", "Silvester", `rel="next"`)
	requireMissing(t, out, "events/2030-W27/weekend")
}

func TestPeriodPagesLeadToTheOtherKinds(t *testing.T) {
	out := buildEvents(t, "periods.json", "en")

	// A weekday leads to the weekend of its week.
	requireContains(t, out, "events/2030-06-14/index.html",
		`<a class="chip is-active" href="../2030-06-14/" aria-current="page">Day<`,
		`href="../2030-W24/weekend/">Weekend<`, `href="../2030-W24/">Week<span class="sr-only">: Week 24</span>`)
	// A week without a weekend leads to the next one that has one.
	requireContains(t, out, "events/2030-07-01/index.html", `href="../2031-W01/weekend/">Weekend<`)
	requireContains(t, out, "events/2030-W24/weekend/index.html",
		`href="../../2030-06-15/">Day<`, `href="../../2030-W24/">Week<`,
		`<a class="chip is-active" href="../../2030-W24/weekend/" aria-current="page">Weekend<`)
	requireContains(t, out, "events/2030-W24/index.html",
		`href="../2030-06-14/">Day<`, `href="../2030-W24/weekend/">Weekend<`)
	// The page of the events leads to those of its first day.
	requireContains(t, out, "events/index.html",
		`href="2030-06-14/">Day<`, `href="2030-W24/weekend/">Weekend<`, `href="2030-W24/">Week<`)
	requireLacks(t, out, "events/index.html", `aria-current="page">Day<`)
	// Above the list, not below a long day.
	page := readFile(t, filepath.Join(out, eventsDir, "index.html"))
	if strings.Index(page, `class="kind-links"`) > strings.Index(page, `class="day-heading"`) {
		t.Error("events/index.html: the links to day, weekend and week are below the list")
	}
	requireContains(t, out, "events/2030-06/index.html", `<a href="../../events/2030-06-14/">Friday, 14 June 2030</a>`)
}

func TestPeriodPagesFollowTheLanguage(t *testing.T) {
	out := buildEvents(t, "periods.json", "de", "en")

	requireContains(t, out, "events/2030-W24/weekend/index.html", "Termine am Wochenende: 15. Juni – 16. Juni 2030</h1>",
		`href="../../../en/events/2030-W24/weekend/" hreflang="en"`,
		`<link rel="alternate" hreflang="en" href="https://musterstadt.test/en/events/2030-W24/weekend/">`)
	requireContains(t, out, "en/events/2030-06-15/index.html", `href="../../../css/style.css"`,
		`<link rel="canonical" href="https://musterstadt.test/en/events/2030-06-15/">`, `href="../2030-W24/">Week<`)
	requireContains(t, out, "events/2030-06-15/index.html", "Termine am Samstag, 15. Juni 2030</h1>")
}

func TestPeriodPagesStayOutOfSitemapAndFormerAddresses(t *testing.T) {
	out := buildEvents(t, "periods.json", "en")

	requireLacks(t, out, "sitemap.xml", "/events/2030-06-14/", "W24")
	requireMissing(t, out, "termine/2030-06-14", "termine/2030-W24")
	for _, file := range []string{"termine/index.html", "termine/2030-06/index.html"} {
		if !fileExists(filepath.Join(out, filepath.FromSlash(file))) {
			t.Errorf("%s is missing", file)
		}
	}
}
