package site

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/settings"
)

// buildEvents builds the static pages of testdata/months, whose clock is
// testNow (Friday, 14 June 2030), with the events of one of its files.
func buildEvents(t *testing.T, events, language string, further ...string) string {
	t.Helper()
	instDir := t.TempDir()
	if err := os.CopyFS(instDir, os.DirFS(filepath.Join("testdata", "months"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(instDir, "data", events), filepath.Join(instDir, "data", "events.json")); err != nil {
		t.Fatal(err)
	}
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	opts := settings.SiteOptions{StaticPages: true, Sitemap: true, Language: language, Languages: further}
	if err := Build(t.Context(), inst, coreWeb, out, opts, fixedNow, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

func requireLacks(t *testing.T, out, file string, unwanted ...string) {
	t.Helper()
	body := readFile(t, filepath.Join(out, filepath.FromSlash(file)))
	for _, s := range unwanted {
		if strings.Contains(body, s) {
			t.Errorf("%s contains %q", file, s)
		}
	}
}

func TestListPageHoldsTheNextSevenDays(t *testing.T) {
	// Act
	out := buildEvents(t, "events.json", "en")

	// Assert: today and the six days after it, then links to the months.
	requireContains(t, out, "events/index.html", "Events in the next seven days</h1>", "Heute Abend", "Letzter Tag der Woche",
		`<h2 class="day-heading" id="2030-06-20">Thursday, 20 June 2030</h2>`,
		`href="../#woche/2030-06-14"`, `href="../events/2030-06/">June 2030</a>`, `href="../events/2030-09/">September 2030</a>`)
	requireLacks(t, out, "events/index.html", "Achter Tag", "Herbstfest", `href="#2030`)
}

func TestMonthPagesHoldTheEventsOfTheirMonth(t *testing.T) {
	// Act
	out := buildEvents(t, "events.json", "en")

	// Assert
	requireContains(t, out, "events/2030-06/index.html", "Events in June 2030</h1>", "Heute Abend", "Achter Tag",
		`<a class="chip" href="#2030-06-21">Fri 21</a>`, `id="2030-06-21"`, `href="../../events/heute-1.html"`,
		`href="../../css/style.css"`, `href="../../#zeitraum/2030-06-01/30"`,
		`<link rel="canonical" href="https://musterstadt.test/events/2030-06/">`,
		`<a class="btn month-steps__next" href="../2030-07/" rel="next">`,
		`<a class="chip is-active" href="../../events/2030-06/" aria-current="page">June 2030</a>`,
		`<a class="app-nav__item is-active" href="../../events/" aria-current="true">`)
	requireLacks(t, out, "events/2030-06/index.html", `rel="prev"`, "Herbstfest")
	requireContains(t, out, "events/2030-09/index.html", "Herbstfest", `href="../2030-08/" rel="prev"`)
	requireLacks(t, out, "events/2030-09/index.html", `rel="next"`)
	requireMissing(t, out, "events/2030-05", "events/2030-10")
}

func TestMonthWithoutEventsLeadsToTheNextOneWithSome(t *testing.T) {
	// Act
	out := buildEvents(t, "events.json", "en")

	// Assert
	requireContains(t, out, "events/2030-07/index.html", "No events are listed for this month",
		`href="../../events/2030-09/">Next events: September 2030</a>`)
	requireLacks(t, out, "sitemap.xml", "2030-07", "2030-08")
	requireContains(t, out, "sitemap.xml", "<loc>https://musterstadt.test/events/2030-06/</loc>", "<loc>https://musterstadt.test/events/2030-09/</loc>")
}

func TestMonthPagesFollowTheLanguage(t *testing.T) {
	// Act
	out := buildEvents(t, "events.json", "de", "en")

	// Assert
	requireContains(t, out, "termine/2030-06/index.html", "Termine im Juni 2030</h1>", ">Fr 21.</a>",
		`href="../../en/events/2030-06/" hreflang="en" lang="en"`, `data-versions="en=../../en/events/2030-06/"`)
	requireContains(t, out, "en/events/2030-06/index.html", `href="../../../css/style.css"`, `<a class="logo" href="../../">`,
		`lang="de">Achter Tag</h3>`, `href="../../../termine/2030-06/" hreflang="de" lang="de"`)
	requireContains(t, out, "de/termine/2030-06/index.html", `data-to="../../../termine/2030-06/"`)
}

func TestFormerAddressesLeadToTheMonthPages(t *testing.T) {
	out := buildEvents(t, "events.json", "en")

	requireContains(t, out, "termine/2030-06/index.html", `data-to="../../events/2030-06/"`, `src="../../js/redirect.js"`)
}

func TestListPageWithoutEvents(t *testing.T) {
	for name, tt := range map[string]struct {
		events string
		want   []string
		lacks  string
	}{
		"none at all": {"none.json", []string{"No events are listed at the moment"}, "monthsHeading"},
		"none within seven days": {"later.json", []string{"No events in the next seven days",
			`href="../events/2030-08/">Next events: August 2030</a>`}, "No events are listed"},
	} {
		t.Run(name, func(t *testing.T) {
			// Act
			out := buildEvents(t, tt.events, "en")

			// Assert
			requireContains(t, out, "events/index.html", tt.want...)
			requireLacks(t, out, "events/index.html", tt.lacks)
		})
	}
}

func TestMonthsFarAheadHaveNoEmptyPagesBetween(t *testing.T) {
	// Arrange
	b := &builder{clk: model.FixedClock(testLoc, testNow), texts: german}
	events := []staticEvent{{Event: model.Event{Date: "2030-06-20"}}, {Event: model.Event{Date: "2040-01-05"}}}

	// Act
	months := b.staticMonths(events)

	// Assert: a year without gaps, then only the one with an event.
	if len(months) != emptyMonths+1 {
		t.Fatalf("%d months, want %d", len(months), emptyMonths+1)
	}
	if last := months[len(months)-1]; last.Slug != "2040-01" || last.Name != "Januar 2040" {
		t.Errorf("last month = %s %s", last.Slug, last.Name)
	}
	if before := months[len(months)-2]; before.Slug != "2031-05" {
		t.Errorf("last month of the year = %s, want 2031-05", before.Slug)
	}
}

var heading = regexp.MustCompile(`<h([1-6])[ >]`)

func TestStaticPagesHaveOneTitleAndHeadingsInOrder(t *testing.T) {
	// Act
	out := buildEvents(t, "events.json", "en")

	// Assert
	for _, file := range []string{"events/index.html", "events/2030-06/index.html", "events/2030-07/index.html",
		"events/heute-1.html", "places/index.html", "places/hof.html"} {
		var levels []string
		for _, m := range heading.FindAllStringSubmatch(readFile(t, filepath.Join(out, filepath.FromSlash(file))), -1) {
			levels = append(levels, m[1])
		}
		if len(levels) == 0 || levels[0] != "1" || slices.Contains(levels[1:], "1") {
			t.Errorf("%s: headings %v, want one h1 first", file, levels)
		}
		for i := 1; i < len(levels); i++ {
			if levels[i] > levels[i-1] && levels[i][0]-levels[i-1][0] > 1 {
				t.Errorf("%s: headings %v skip a level", file, levels)
			}
		}
	}
}

func TestEventPageHasTheFactsOfTheApp(t *testing.T) {
	// Act
	out := buildEvents(t, "events.json", "en")

	// Assert: the event itself names neither address nor coordinates.
	requireContains(t, out, "events/heute-1.html",
		`<a class="detail__back" href="2030-06/#2030-06-14">`, `</svg> June 2030</a>`,
		`<dl class="fact-list">`, `<a href="../places/hof.html">Hof</a><span class="fact-line">Weg 1, 99999 Musterstadt</span>`,
		`<dd>Needed · Ticket needed</dd>`, `<dd>Family and children</dd>`, `<path d="M1 1"/>`, `data-lat="51.16"`,
		`href="../kalender/termin/heute-1.ics" download="heute-1.ics"`, `href="../#tag/2030-06-14"`,
		`Source: Kiezkalender · As of`)
	// The organiser is the place, and the link of the event leads to this site.
	requireLacks(t, out, "events/heute-1.html", "Organiser</dt>", "Visit event page")
	requireContains(t, out, "events/achter-1.html", "Verein e. V.", "Visit event page", "Sources: Entered by hand, Kiezkalender",
		"<dd>Not needed</dd>")
	if _, err := os.Stat(filepath.Join(out, "kalender", "termin", "heute-1.ics")); err != nil {
		t.Error(err)
	}
}

func TestPlacesPageHasTheCardsOfTheApp(t *testing.T) {
	// Act
	out := buildEvents(t, "events.json", "en")

	// Assert
	requireContains(t, out, "places/index.html", "Places (3)</h1>", "<span>Weg 1, 99999 Musterstadt</span>", "1 upcoming event</span>",
		`<a class="app-nav__item is-active" href="../places/" aria-current="page">`)
	page := readFile(t, filepath.Join(out, "places", "index.html"))
	order := []int{strings.Index(page, ">Hof</h3>"), strings.Index(page, ">Ährenfeld</h3>"), strings.Index(page, ">Bude</h3>")}
	if !slices.IsSorted(order) || order[0] < 0 {
		t.Errorf("places at %v: want the one with events first, then by name", order)
	}
	requireContains(t, out, "places/bude.html", "No events are known here at the moment", `<path d="M2 2"/>`)
}

func TestStaticPagesFindWhatTheyLinkTo(t *testing.T) {
	// Act
	out := buildEvents(t, "events.json", "de", "en")

	// Assert: every relative link leads to a file of the site.
	link := regexp.MustCompile(`(?:href|src|action)="(\.[^"#?:]*|[^"#?:/]+[^"#?:]*)[#?"]`)
	for _, file := range []string{"termine/index.html", "termine/2030-06/index.html", "termine/2030-07/index.html", "termine/heute-1.html",
		"orte/index.html", "orte/hof.html", "en/events/index.html", "en/events/2030-09/index.html", "en/events/heute-1.html", "en/places/hof.html"} {
		dir := filepath.Dir(filepath.Join(out, filepath.FromSlash(file)))
		links := link.FindAllStringSubmatch(readFile(t, filepath.Join(out, filepath.FromSlash(file))), -1)
		if len(links) < 10 {
			t.Fatalf("%s: only %d links found", file, len(links))
		}
		for _, m := range links {
			target := filepath.Join(dir, filepath.FromSlash(m[1]))
			if strings.HasSuffix(m[1], "/") {
				target = filepath.Join(target, "index.html")
			}
			if !fileExists(target) {
				t.Errorf("%s links to %s, which does not exist", file, m[1])
			}
		}
	}
}

func TestAddressWithoutName(t *testing.T) {
	for _, tt := range []struct{ address, name, want string }{
		{"Weg 1", "", "Weg 1"},
		{"HOF, Weg 1", "Hof", "Weg 1"},
		{" Hof ", "hof", ""},
		{"Hofgasse 2, Musterstadt", "Hof", "Hofgasse 2, Musterstadt"},
	} {
		if got := addressWithoutName(tt.address, tt.name); got != tt.want {
			t.Errorf("addressWithoutName(%q, %q) = %q, want %q", tt.address, tt.name, got, tt.want)
		}
	}
}
