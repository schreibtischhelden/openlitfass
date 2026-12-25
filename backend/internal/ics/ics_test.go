package ics

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/writer"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

// german are the texts of the shipped catalogue.
var german = func() *i18n.Catalogue {
	texts, err := i18n.Load(filepath.Join("..", "..", "..", "web"), "de")
	if err != nil {
		panic(err)
	}
	return texts
}()

var stamp = time.Date(2026, 12, 14, 5, 0, 0, 0, time.UTC)

func cal(collapse bool, events ...model.Event) Calendar {
	return Calendar{Host: "musterstadt.test", SiteURL: "https://musterstadt.test", Location: berlin, Stamp: stamp, Texts: german, Collapse: collapse, Events: events}
}

// unfold reverses line folding so tests can look at whole content lines.
func unfold(b []byte) []string {
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(b), "\r\n ", ""), "\r\n"), "\r\n")
}

func has(t *testing.T, lines []string, want string) {
	t.Helper()
	for _, l := range lines {
		if l == want {
			return
		}
	}
	t.Errorf("missing line %q in\n%s", want, strings.Join(lines, "\n"))
}

func count(lines []string, prefix string) int {
	n := 0
	for _, l := range lines {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func TestRender_TimedEvent(t *testing.T) {
	// Arrange
	e := model.Event{ID: "konzert-1a2b3c4d", Title: "Konzert", Date: "2026-12-20", StartTime: "19:00", EndTime: "21:30",
		Category: "Musik", Location: model.Location{Name: "Kirche", Address: "Hauptstr. 1"}, URL: "https://veranstalter.example/k"}

	// Act
	lines := unfold(Render(cal(false, e)))

	// Assert
	has(t, lines, "UID:konzert-1a2b3c4d@musterstadt.test")
	has(t, lines, "DTSTAMP:20261214T050000Z")
	has(t, lines, "DTSTART;TZID=Europe/Berlin:20261220T190000")
	has(t, lines, "DTEND;TZID=Europe/Berlin:20261220T213000")
	has(t, lines, "SUMMARY:Konzert")
	has(t, lines, `LOCATION:Kirche\, Hauptstr. 1`)
	has(t, lines, "CATEGORIES:Musik")
	has(t, lines, "URL:https://veranstalter.example/k")
	has(t, lines, "BEGIN:VTIMEZONE")
	if count(lines, "METHOD:") != 0 || count(lines, "X-WR-CALNAME") != 0 {
		t.Error("a single event file has no feed properties")
	}
}

func TestRender_AllDayEventHasNoTimezone(t *testing.T) {
	e := model.Event{ID: "markt-1", Title: "Markt", Date: "2026-12-31"}

	lines := unfold(Render(cal(false, e)))

	has(t, lines, "DTSTART;VALUE=DATE:20261231")
	has(t, lines, "DTEND;VALUE=DATE:20270101")
	if count(lines, "BEGIN:VTIMEZONE") != 0 {
		t.Error("VTIMEZONE without any timed event")
	}
}

func TestRender_EndAfterMidnightIsOnTheFollowingDay(t *testing.T) {
	cases := []struct {
		name, date, start, end, wantStart, wantEnd string
	}{
		{"midnight", "2026-12-20", "22:00", "02:00", "20261220T220000", "20261221T020000"},
		{"ends at midnight", "2026-12-20", "20:00", "00:00", "20261220T200000", "20261221T000000"},
		{"end of month", "2027-04-30", "22:00", "02:00", "20270430T220000", "20270501T020000"},
		{"end of February in a leap year", "2028-02-28", "22:00", "02:00", "20280228T220000", "20280229T020000"},
		{"end of year", "2026-12-31", "22:00", "02:00", "20261231T220000", "20270101T020000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := model.Event{ID: "party-1", Title: "Party", Date: tc.date, StartTime: tc.start, EndTime: tc.end}

			lines := unfold(Render(cal(false, e)))

			has(t, lines, "DTSTART;TZID=Europe/Berlin:"+tc.wantStart)
			has(t, lines, "DTEND;TZID=Europe/Berlin:"+tc.wantEnd)
		})
	}
}

// A calendar app reads a local time that occurs twice as the first one and
// one that does not exist with the offset before the gap (RFC 5545 3.3.5),
// so 22:00–02:00 lasts four hours on both clock-change nights.
func TestRender_OvernightEventOnClockChangeNights(t *testing.T) {
	cases := []struct {
		name, date, onset, wantEnd string
	}{
		{"spring", "2027-03-27", "DTSTART:20270328T020000", "20270328T020000"},
		{"autumn", "2027-10-30", "DTSTART:20271031T030000", "20271031T020000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := model.Event{ID: "party-1", Title: "Party", Date: tc.date, StartTime: "22:00", EndTime: "02:00"}

			lines := unfold(Render(cal(false, e)))

			has(t, lines, "DTEND;TZID=Europe/Berlin:"+tc.wantEnd)
			has(t, lines, tc.onset) // the change is in the VTIMEZONE
		})
	}
}

// DTEND must be later than DTSTART (RFC 5545 3.8.2.2); a timed event
// without one ends when it starts.
func TestRender_WithoutLaterEndThereIsNoDTEND(t *testing.T) {
	for name, end := range map[string]string{"end equals start": "22:00", "no end": "", "invalid end": "26:00"} {
		t.Run(name, func(t *testing.T) {
			e := model.Event{ID: "party-1", Title: "Party", Date: "2026-12-20", StartTime: "22:00", EndTime: end}

			lines := unfold(Render(cal(false, e)))

			if count(lines, "DTEND") != 0 {
				t.Errorf("unexpected DTEND: %v", lines)
			}
		})
	}
}

func TestCollapse_OvernightSeriesEndsOnTheFollowingDay(t *testing.T) {
	ev := daily("Nachtschicht", "22:00", "2026-12-30", "2026-12-31", "2027-01-01")
	for i := range ev {
		ev[i].EndTime = "02:00"
	}

	lines := unfold(Render(cal(true, ev...)))

	has(t, lines, "DTSTART;TZID=Europe/Berlin:20261230T220000")
	has(t, lines, "DTEND;TZID=Europe/Berlin:20261231T020000")
	has(t, lines, "RRULE:FREQ=DAILY;COUNT=3")
}

func TestRender_Cancelled(t *testing.T) {
	e := model.Event{ID: "lesung-1", Title: "Lesung", Date: "2026-12-20", Cancelled: true}

	lines := unfold(Render(cal(true, e)))

	has(t, lines, "SUMMARY:Abgesagt: Lesung")
	has(t, lines, "STATUS:CANCELLED")
}

func TestRender_InjectionIsEscaped(t *testing.T) {
	// Arrange: line ends and control characters from a foreign feed must
	// not start properties or components of their own.
	e := model.Event{ID: "x-1", Title: "Titel\r\nBEGIN:VALARM X;Y,Z\\", Date: "2026-12-20",
		Description: "a\rb\x00c\x1b\u0085d\te", URL: "javascript:alert(1)"}

	// Act
	out := Render(cal(false, e))
	lines := unfold(out)

	// Assert
	has(t, lines, `SUMMARY:Titel\nBEGIN:VALARM\nX\;Y\,Z\\`)
	has(t, lines, `DESCRIPTION:a\nbc\nd e`)
	has(t, lines, "URL:https://musterstadt.test/#x-1")
	if count(lines, "BEGIN:VALARM") != 0 {
		t.Error("injected component")
	}
	for _, l := range strings.Split(string(out), "\r\n") {
		if strings.ContainsAny(l, "\r\n\x00\x1b") {
			t.Errorf("raw control character in line %q", l)
		}
	}
}

func TestRender_URLWithSpaceFallsBack(t *testing.T) {
	e := model.Event{ID: "y-1", Title: "Y", Date: "2026-12-20", URL: "https://a.example/x y"}

	lines := unfold(Render(Calendar{Host: "h", Stamp: stamp, Events: []model.Event{e}}))

	if count(lines, "URL:") != 0 {
		t.Errorf("unsafe URL without site URL should be left out: %v", lines)
	}
}

func TestRender_FoldsLongLinesWithoutSplittingUTF8(t *testing.T) {
	e := model.Event{ID: "z-1", Title: strings.Repeat("Größe ", 40), Date: "2026-12-20"}

	out := Render(cal(false, e))

	for _, l := range strings.Split(string(out), "\r\n") {
		if len(l) > 75 {
			t.Errorf("line longer than 75 octets: %d", len(l))
		}
		if !utf8.ValidString(l) {
			t.Error("split UTF-8 sequence")
		}
	}
	for _, l := range unfold(out) {
		if strings.HasPrefix(l, "SUMMARY:") && l != "SUMMARY:"+strings.Repeat("Größe ", 40) {
			t.Errorf("unfolded summary differs: %q", l)
		}
	}
}

func TestRender_FeedHeader(t *testing.T) {
	c := cal(true)
	c.Name = "Musterstadt; Kultur"

	lines := unfold(Render(c))

	has(t, lines, "METHOD:PUBLISH")
	has(t, lines, `X-WR-CALNAME:Musterstadt\; Kultur`)
	has(t, lines, "X-WR-TIMEZONE:Europe/Berlin")
	has(t, lines, "REFRESH-INTERVAL;VALUE=DURATION:PT6H")
}

func TestRender_TimezoneTransitions(t *testing.T) {
	e := model.Event{ID: "a-1", Title: "A", Date: "2027-06-01", StartTime: "10:00"}

	lines := unfold(Render(cal(false, e)))

	// 2027: summer time from 28 March 02:00 CET, winter time from
	// 31 October 03:00 CEST.
	has(t, lines, "DTSTART:20270328T020000")
	has(t, lines, "DTSTART:20271031T030000")
	has(t, lines, "TZOFFSETFROM:+0100")
	has(t, lines, "TZOFFSETTO:+0200")
	has(t, lines, "TZNAME:CEST")
	if n := count(lines, "BEGIN:DAYLIGHT"); n != 2 { // 2026, 2027
		t.Errorf("DAYLIGHT components = %d, want 2", n)
	}
}

func TestRender_TimezoneWithoutDST(t *testing.T) {
	utc := cal(false, model.Event{ID: "a-1", Title: "A", Date: "2027-06-01", StartTime: "10:00"})
	utc.Location = time.UTC

	lines := unfold(Render(utc))

	has(t, lines, "TZID:UTC")
	has(t, lines, "DTSTART:19700101T000000")
	has(t, lines, "TZOFFSETTO:+0000")
}

func daily(title, start string, dates ...string) []model.Event {
	var out []model.Event
	for i, d := range dates {
		out = append(out, model.Event{ID: title + "-" + d, Title: title, Date: d, StartTime: start,
			Location: model.Location{Name: "Hof"}, Description: "Tiere", URL: "https://hof.example/" + string(rune('a'+i))})
	}
	return out
}

func TestRender_SharedZoneCacheDoesNotChangeOutput(t *testing.T) {
	berlin := cal(false).Location
	cases := []struct {
		loc  *time.Location
		date string
	}{
		{berlin, "2027-06-01"},
		{berlin, "2029-06-01"},
		{time.UTC, "2027-06-01"},
		{berlin, "2027-12-01"},
	}
	zones := &ZoneCache{}
	// Twice, so that the second round is served from the cache.
	for range 2 {
		for _, tc := range cases {
			c := cal(false, model.Event{ID: "a-1", Title: "A", Date: tc.date, StartTime: "10:00"})
			c.Location = tc.loc
			want := string(Render(c))

			c.Zones = zones
			got := string(Render(c))

			if got != want {
				t.Errorf("%v %s with cache:\n%s\nwithout:\n%s", tc.loc, tc.date, got, want)
			}
		}
	}
	if n := len(zones.blocks); n != 3 { // Berlin 2027 and 2029, UTC 2027
		t.Errorf("cached blocks = %d, want 3", n)
	}
}

func TestCollapse_TimedDailySeriesWithGap(t *testing.T) {
	// Arrange: five days, the 3rd missing.
	ev := daily("Hof geöffnet", "09:00", "2026-12-15", "2026-12-16", "2026-12-18", "2026-12-19")

	// Act
	lines := unfold(Render(cal(true, ev...)))

	// Assert
	if n := count(lines, "BEGIN:VEVENT"); n != 1 {
		t.Fatalf("VEVENTs = %d, want 1", n)
	}
	has(t, lines, "DTSTART;TZID=Europe/Berlin:20261215T090000")
	has(t, lines, "RRULE:FREQ=DAILY;COUNT=5")
	has(t, lines, "EXDATE;TZID=Europe/Berlin:20261217T090000")
	has(t, lines, "URL:https://hof.example/a")
	if count(lines, "UID:serie-") != 1 {
		t.Error("series UID")
	}
}

func TestCollapse_SeriesUIDIsStableWhenDaysPass(t *testing.T) {
	a := collapse(daily("Ausstellung", "", "2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17"))
	b := collapse(daily("Ausstellung", "", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"))

	if len(a) != 1 || len(b) != 1 || a[0].UID != b[0].UID || a[0].UID == "" {
		t.Fatalf("UIDs %v / %v", a, b)
	}
}

func TestCollapse_AllDayWithoutGapIsSpan(t *testing.T) {
	ev := daily("Ausstellung", "", "2026-12-30", "2026-12-31", "2027-01-01")

	lines := unfold(Render(cal(true, ev...)))

	has(t, lines, "DTSTART;VALUE=DATE:20261230")
	has(t, lines, "DTEND;VALUE=DATE:20270102")
	if count(lines, "RRULE") != 0 {
		t.Error("span must not have an RRULE")
	}
}

func TestCollapse_AllDayWithGapIsDateSeries(t *testing.T) {
	ev := daily("Ausstellung", "", "2026-12-14", "2026-12-15", "2026-12-17")

	lines := unfold(Render(cal(true, ev...)))

	has(t, lines, "RRULE:FREQ=DAILY;COUNT=4")
	has(t, lines, "EXDATE;VALUE=DATE:20261216")
}

func TestCollapse_KeepsSinglesWhenNotDaily(t *testing.T) {
	cases := map[string][]model.Event{
		"too few":      daily("Markt", "08:00", "2026-12-14", "2026-12-15"),
		"weekly":       daily("Markt", "08:00", "2026-12-14", "2026-12-21", "2026-12-28", "2027-01-04"),
		"two per day":  daily("Markt", "08:00", "2026-12-14", "2026-12-14", "2026-12-15", "2026-12-16"),
		"other titles": append(daily("A", "08:00", "2026-12-14"), append(daily("B", "08:00", "2026-12-15"), daily("C", "08:00", "2026-12-16")...)...),
	}
	for name, ev := range cases {
		t.Run(name, func(t *testing.T) {
			items := collapse(ev)

			if len(items) != len(ev) {
				t.Errorf("items = %d, want %d singles", len(items), len(ev))
			}
		})
	}
}

func TestCollapse_DifferentStartTimesAreSeparate(t *testing.T) {
	ev := append(daily("Führung", "10:00", "2026-12-14", "2026-12-15", "2026-12-16"),
		daily("Führung", "14:00", "2026-12-14", "2026-12-15", "2026-12-16")...)

	items := collapse(ev)

	if len(items) != 2 || items[0].UID == items[1].UID {
		t.Errorf("want two series, got %+v", items)
	}
}

func TestCollapse_CancelledDayLeavesSeries(t *testing.T) {
	// Arrange
	ev := daily("Hof", "09:00", "2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17")
	ev[2].Cancelled = true

	// Act
	lines := unfold(Render(cal(true, ev...)))

	// Assert
	if n := count(lines, "BEGIN:VEVENT"); n != 2 {
		t.Fatalf("VEVENTs = %d, want series + cancelled single", n)
	}
	has(t, lines, "EXDATE;TZID=Europe/Berlin:20261216T090000")
	has(t, lines, "UID:Hof-2026-12-16@musterstadt.test")
	has(t, lines, "STATUS:CANCELLED")
}

func TestRender_NoCollapseForSingleDownloads(t *testing.T) {
	ev := daily("Hof", "09:00", "2026-12-14", "2026-12-15", "2026-12-16")

	lines := unfold(Render(cal(false, ev...)))

	if n := count(lines, "BEGIN:VEVENT"); n != 3 {
		t.Errorf("VEVENTs = %d, want 3", n)
	}
}

func TestRender_UIDIsStableAcrossFuzzyMergeWinners(t *testing.T) {
	// Arrange: the same merged event, once won by each source.
	a := model.Event{ID: "konzert-bbbb", Aliases: []string{"konzert-aaaa"}, Title: "Konzert", Date: "2026-12-20"}
	b := model.Event{ID: "konzert-aaaa", Aliases: []string{"konzert-bbbb"}, Title: "Konzert", Date: "2026-12-20"}

	// Act
	la, lb := unfold(Render(cal(false, a))), unfold(Render(cal(false, b)))

	// Assert
	has(t, la, "UID:konzert-aaaa@musterstadt.test")
	has(t, lb, "UID:konzert-aaaa@musterstadt.test")
}

func TestRender_UIDSurvivesTheFuzzyMergeWinnerDroppingTheEvent(t *testing.T) {
	// Arrange: two runs of the writer; in the second the winning source
	// no longer lists the event.
	d := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	venue := func() model.Event {
		return model.Event{Title: "Sweeney Todd", Date: d, StartTime: "19:30", Source: model.SourceRef{Name: "theater", SourceID: "1"}}
	}
	agg := func() model.Event {
		return model.Event{Title: "Sweeney Todd: Kaisersaal-Spezial", Date: d, StartTime: "19:30", Source: model.SourceRef{Name: "kulturkalender", SourceID: "1"}}
	}
	opts := writer.Options{Priority: map[string]int{"theater": 10}, FuzzyMerge: true}
	path := filepath.Join(t.TempDir(), "events.json")
	first, err := writer.WriteWith(path, []model.Event{venue(), agg()}, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.Previous = first
	second, err := writer.WriteWith(path, []model.Event{agg()}, opts)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	l1, l2 := unfold(Render(cal(false, first...))), unfold(Render(cal(false, second...)))

	// Assert
	uid := "UID:" + first[0].ID + "@musterstadt.test"
	has(t, l1, uid)
	has(t, l2, uid)
}

func TestRender_Postponed(t *testing.T) {
	e := model.Event{ID: "lesung-1", Title: "Lesung", Date: "2026-12-20", Cancelled: true, Postponed: true}

	lines := unfold(Render(cal(true, e)))

	has(t, lines, "SUMMARY:Verschoben: Lesung")
	has(t, lines, "STATUS:CANCELLED")
}

func TestRender_SoldOutNote(t *testing.T) {
	// Arrange
	soldOut := model.Event{ID: "konzert-1", Title: "Konzert", Date: "2026-12-20", Description: "Mit Band.", SoldOut: true}
	noText := model.Event{ID: "konzert-2", Title: "Konzert 2", Date: "2026-12-21", SoldOut: true}
	cancelled := model.Event{ID: "konzert-3", Title: "Konzert 3", Date: "2026-12-22", SoldOut: true, Cancelled: true}

	// Act
	lines := unfold(Render(cal(false, soldOut, noText, cancelled)))

	// Assert
	has(t, lines, `DESCRIPTION:Ausverkauft.\n\nMit Band.`)
	has(t, lines, "DESCRIPTION:Ausverkauft.")
	has(t, lines, "SUMMARY:Konzert")
	if n := count(lines, "DESCRIPTION"); n != 2 {
		t.Errorf("DESCRIPTION lines = %d, want 2 (no note for the cancelled one)", n)
	}
}

func TestCollapse_SoldOutDaysFormOwnSeries(t *testing.T) {
	// Arrange
	ev := daily("Show", "20:00", "2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-19")
	for i := range ev[:3] {
		ev[i].SoldOut = true
	}

	// Act
	items := collapse(ev)

	// Assert
	if len(items) != 2 || !items[0].SoldOut || items[1].SoldOut {
		t.Errorf("want a sold-out and an open series, got %+v", items)
	}
}
