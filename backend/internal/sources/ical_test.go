package sources

import (
	"os"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
)

func icalWindow(from string, days int) (time.Time, time.Time) {
	f, _ := time.ParseInLocation("2006-01-02", from, testLoc)
	return f, f.AddDate(0, 0, days)
}

func cal(events ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" + strings.Join(events, "") + "END:VCALENDAR\r\n"
}

func TestICalEventsManagerExport(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("testdata/events-manager.ics")
	if err != nil {
		t.Fatal(err)
	}
	from, to := icalWindow("2026-11-20", 365)
	evs, err := parseICal(string(body), config.Source{Name: "fb"}, from, to, liveClock, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 {
		t.Fatalf("want 1 event, got %d", len(evs))
	}
	e := evs[0]
	checks := map[string][2]string{
		"title":    {e.Title, "Sommerkonzert – Musterverein"},
		"date":     {e.Date, "2027-07-09"},
		"start":    {e.StartTime, "19:00"},
		"end":      {e.EndTime, ""}, // DTEND == DTSTART means "no end"
		"category": {e.Category, "Konzert"},
		"place":    {e.Location.Name, "Große Bühne"},
		"address":  {e.Location.Address, "Musterstraße 5, Musterstadt, 99999, Deutschland"},
		"url":      {e.URL, "https://buehne.test/events/sommerkonzert-musterverein/"},
		"uid":      {e.Source.SourceID, "977@buehne.test"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	if !strings.Contains(e.Description, "Erika Mustermann auf der Beispiel-Bühne") || !strings.Contains(e.Description, "\n\n") {
		t.Errorf("description not unfolded/unescaped properly: %q", e.Description)
	}
	if e.Price.Free || e.Price.Amount != nil {
		t.Errorf("iCal has no price, want unknown, got %+v", e.Price)
	}
}

func TestICalTimeForms(t *testing.T) {
	t.Parallel()
	body := cal(
		"BEGIN:VEVENT\r\nUID:utc\r\nSUMMARY:UTC\r\nDTSTART:20261201T170000Z\r\nDTEND:20261201T183000Z\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:tz\r\nSUMMARY:London\r\nDTSTART;TZID=Europe/London:20261202T100000\r\nDURATION:PT2H\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:float\r\nSUMMARY:Floating\r\nDTSTART:20261203T200000\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:allday\r\nSUMMARY:All day\r\nDTSTART;VALUE=DATE:20261204\r\nDTEND;VALUE=DATE:20261205\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:cancel\r\nSUMMARY:Cancelled\r\nSTATUS:CANCELLED\r\nDTSTART:20261205T100000\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:alarm\r\nSUMMARY:With alarm\r\nDTSTART:20261206T100000\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nSUMMARY:not the title\r\nEND:VALARM\r\nEND:VEVENT\r\n",
	)
	from, to := icalWindow("2026-11-20", 60)
	evs, _ := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil, nil)
	got := map[string]string{}
	for _, e := range evs {
		got[e.Source.SourceID] = e.Title + "|" + e.Date + "|" + e.StartTime + "|" + e.EndTime
		if e.Cancelled != (e.Source.SourceID == "cancel") {
			t.Errorf("%s: cancelled = %v", e.Source.SourceID, e.Cancelled)
		}
	}
	want := map[string]string{
		"utc":    "UTC|2026-12-01|18:00|19:30",    // 17:00Z = 18:00 Berlin (winter)
		"tz":     "London|2026-12-02|11:00|13:00", // 10:00 London = 11:00 Berlin
		"float":  "Floating|2026-12-03|20:00|",    // floating = instance time
		"allday": "All day|2026-12-04||",
		"alarm":  "With alarm|2026-12-06|10:00|",
		"cancel": "Cancelled|2026-12-05|10:00|",
	}
	if len(got) != len(want) {
		t.Errorf("got %v", got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %q, want %q", k, got[k], w)
		}
	}
}

func TestICalGeo(t *testing.T) {
	t.Parallel()
	// Arrange: one valid GEO, the rest broken in different ways.
	ev := func(uid, geo string) string {
		return "BEGIN:VEVENT\r\nUID:" + uid + "\r\nSUMMARY:" + uid + "\r\nDTSTART:20261201T170000Z\r\n" + geo + "END:VEVENT\r\n"
	}
	body := cal(
		ev("ok", "GEO:52.553;13.462\r\n"),
		ev("none", ""),
		ev("range", "GEO:95.1;13.4\r\n"),
		ev("text", "GEO:north;east\r\n"),
		ev("comma", "GEO:52.5,13.4\r\n"),
		ev("zero", "GEO:0;0\r\n"),
	)
	from, to := icalWindow("2026-11-20", 60)

	// Act
	evs, err := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil, nil)

	// Assert
	if err != nil || len(evs) != 6 {
		t.Fatalf("want 6 events, got %d, %v", len(evs), err)
	}
	for _, e := range evs {
		hasGeo := e.Location.Lat != nil && e.Location.Lng != nil
		if want := e.Source.SourceID == "ok"; hasGeo != want {
			t.Errorf("%s: coordinates %v, want %v", e.Source.SourceID, hasGeo, want)
		}
		if e.Source.SourceID == "ok" && (*e.Location.Lat != 52.553 || *e.Location.Lng != 13.462) {
			t.Errorf("ok: %v,%v", *e.Location.Lat, *e.Location.Lng)
		}
	}
}

// Some exporters write every date of a series as a separate VEVENT with
// the same UID (no RRULE): each date must keep its own id.
func TestICalSharedUIDWithoutRRule(t *testing.T) {
	t.Parallel()
	body := cal(
		"BEGIN:VEVENT\r\nUID:series\r\nSUMMARY:Spielrunde\r\nDTSTART:20261130T160000\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:series\r\nSUMMARY:Spielrunde\r\nDTSTART:20261207T160000\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:single\r\nSUMMARY:Einzeln\r\nDTSTART:20261201T100000\r\nEND:VEVENT\r\n",
	)
	from, to := icalWindow("2026-11-20", 60)
	evs, _ := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil, nil)
	ids := map[string]bool{}
	for _, e := range evs {
		ids[e.Source.SourceID] = true
	}
	if len(ids) != 3 || !ids["single"] {
		t.Errorf("ids = %v, want 3 distinct ids, plain UID kept for the single event", ids)
	}
}

func TestICalMultiDayAllDayEventRunsEveryDay(t *testing.T) {
	t.Parallel()
	// Arrange: an exhibition that started before the window and is still running.
	body := cal("BEGIN:VEVENT\r\nUID:expo\r\nSUMMARY:Ausstellung\r\nDTSTART;VALUE=DATE:20261002\r\nDTEND;VALUE=DATE:20270101\r\nEND:VEVENT\r\n")
	from, to := icalWindow("2026-12-29", 30)

	// Act
	evs, err := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range evs {
		got = append(got, e.Date+" "+e.StartTime+" "+e.Source.SourceID)
	}
	want := []string{"2026-12-29  expo|2026-12-29", "2026-12-30  expo|2026-12-30", "2026-12-31  expo|2026-12-31"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestICalMultiDayTimedEventKeepsStartTimeOnFirstDay(t *testing.T) {
	t.Parallel()
	// Arrange: a weekend festival Friday 18:00 to Sunday 14:00.
	body := cal("BEGIN:VEVENT\r\nUID:fest\r\nSUMMARY:Fest\r\nDTSTART:20261204T180000\r\nDTEND:20261206T140000\r\nEND:VEVENT\r\n")
	from, to := icalWindow("2026-11-27", 30)

	// Act
	evs, _ := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil, nil)

	// Assert
	var got []string
	for _, e := range evs {
		got = append(got, e.Date+" "+e.StartTime+"-"+e.EndTime)
	}
	want := []string{"2026-12-04 18:00-", "2026-12-05 -", "2026-12-06 -"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestICalShortEventsStaySingle(t *testing.T) {
	t.Parallel()
	// Arrange: an overnight party and a one-day all-day event.
	body := cal(
		"BEGIN:VEVENT\r\nUID:party\r\nSUMMARY:Party\r\nDTSTART:20261204T220000\r\nDTEND:20261205T030000\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:day\r\nSUMMARY:Tag\r\nDTSTART;VALUE=DATE:20261210\r\nDTEND;VALUE=DATE:20261211\r\nEND:VEVENT\r\n",
	)
	from, to := icalWindow("2026-11-27", 30)

	// Act
	evs, _ := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil, nil)

	// Assert
	if len(evs) != 2 || evs[0].Source.SourceID != "party" || evs[1].Source.SourceID != "day" {
		t.Errorf("want two single events with plain ids, got %+v", evs)
		return
	}
	if evs[0].Date != "2026-12-04" || evs[0].StartTime != "22:00" || evs[0].EndTime != "03:00" {
		t.Errorf("party past midnight keeps its end, got %s %s-%s", evs[0].Date, evs[0].StartTime, evs[0].EndTime)
	}
}

func TestICalMultiDayEventEndsAtWindow(t *testing.T) {
	t.Parallel()
	// Arrange: a long exhibition beyond the window.
	body := cal("BEGIN:VEVENT\r\nUID:long\r\nSUMMARY:Lang\r\nDTSTART;VALUE=DATE:20261101\r\nDURATION:P365D\r\nEND:VEVENT\r\n")
	from, to := icalWindow("2026-11-27", 10)

	// Act
	evs, _ := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil, nil)

	// Assert
	if len(evs) != 10 || evs[0].Date != "2026-11-27" || evs[9].Date != "2026-12-06" {
		t.Errorf("want 10 days 2026-11-27..2026-12-06, got %d events", len(evs))
	}
}

// brokenExport mimics the TYPO3 tx_cal export of kirche-mv.de: content lines
// end with CRLF, but long values are wrapped with a bare LF (the space at
// the wrap is dropped), LOCATION parts sit on bare-LF + tab lines, quotes
// are written as \", ORGANIZER is a plain name and local times carry a "Z"
// after a fixed one-hour subtraction.
const brokenExport = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" +
	"BEGIN:VEVENT\r\nUID:1\r\n" +
	"LOCATION:* Dorfkirche Beispielhausen\n\t* Kirchweg 3 \n\t* 99999 Beispielhausen\r\n" +
	"SUMMARY:Konzert mit dem Chor \\\"Klangfarben\\\" und dem\nPosaunenchor\r\n" +
	"DESCRIPTION:Ein Abend mit Liedern zum Mitsingen. Weitere Infos unter\nhttps://musterstadt.test/konzert und vor Ort.\r\n" +
	"ORGANIZER:Kirchengemeinde Beispielhausen -\nwww.musterstadt.test\r\n" +
	"DTSTART:20261002T090000Z\r\nDTEND:20261002T100000Z\r\n" +
	"URL:https://musterstadt.test/veranstaltung/1\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:2\r\nLOCATION:* Gemeindehaus\r\nSUMMARY:Andacht\r\n" +
	"ORGANIZER:mailto:info@musterstadt.test\r\n" +
	"DTSTART:20261129T090000Z\r\nEND:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func TestICalLenientBrokenExport(t *testing.T) {
	t.Parallel()
	from, to := icalWindow("2026-09-01", 120)
	evs, err := parseICal(brokenExport, config.Source{Name: "k", Organizer: "Fallback"}, from, to, liveClock, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("want 2 events, got %d", len(evs))
	}
	e := evs[0]
	checks := map[string][2]string{
		"title":       {e.Title, `Konzert mit dem Chor "Klangfarben" und dem Posaunenchor`},
		"description": {e.Description, "Ein Abend mit Liedern zum Mitsingen. Weitere Infos unter https://musterstadt.test/konzert und vor Ort."},
		"organizer":   {e.Organizer, "Kirchengemeinde Beispielhausen - www.musterstadt.test"},
		"place":       {e.Location.Name, "Dorfkirche Beispielhausen"},
		"address":     {e.Location.Address, "Kirchweg 3, 99999 Beispielhausen"},
		"url":         {e.URL, "https://musterstadt.test/veranstaltung/1"},
		"start":       {e.StartTime, "11:00"}, // UTC trusted without icalUTCAs
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	if got := evs[1]; got.Organizer != "Fallback" || got.Location.Name != "* Gemeindehaus" {
		t.Errorf("mailto ORGANIZER must not become a name, single-line LOCATION stays as is: %q, %q", got.Organizer, got.Location.Name)
	}
}

func TestICalUTCAs(t *testing.T) {
	t.Parallel()
	from, to := icalWindow("2026-09-01", 120)
	tests := map[string][3]string{ // icalUTCAs -> October start, October end, November start
		"+01:00": {"10:00", "11:00", "10:00"},
		"+0100":  {"10:00", "11:00", "10:00"},
		"local":  {"09:00", "10:00", "09:00"},
	}
	for opt, want := range tests {
		evs, err := parseICal(brokenExport, config.Source{Name: "k", ICalUTCAs: opt}, from, to, liveClock, 0, nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", opt, err)
		}
		got := [3]string{evs[0].StartTime, evs[0].EndTime, evs[1].StartTime}
		if got != want {
			t.Errorf("icalUTCAs %s: got %v, want %v", opt, got, want)
		}
	}
	if _, err := parseICal(brokenExport, config.Source{Name: "k", ICalUTCAs: "MEZ"}, from, to, liveClock, 0, nil, nil); err == nil {
		t.Error("invalid icalUTCAs must be an error")
	}
}

func TestICalImage(t *testing.T) {
	t.Parallel()
	body := cal(
		"BEGIN:VEVENT\r\nUID:image\r\nSUMMARY:Image\r\nDTSTART:20261201T170000Z\r\nIMAGE;VALUE=URI;DISPLAY=BADGE:https://musterstadt.test/i.png\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:attach\r\nSUMMARY:Attach\r\nDTSTART:20261201T170000Z\r\nATTACH;FMTTYPE=application/pdf:https://musterstadt.test/f.pdf\r\nATTACH;FMTTYPE=image/jpeg:https://musterstadt.test/a.jpg\r\nEND:VEVENT\r\n",
		"BEGIN:VEVENT\r\nUID:inline\r\nSUMMARY:Inline\r\nDTSTART:20261201T170000Z\r\nATTACH;FMTTYPE=image/png;ENCODING=BASE64;VALUE=BINARY:AAAA\r\nEND:VEVENT\r\n",
	)
	from, to := icalWindow("2026-11-20", 60)
	evs, err := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range evs {
		got[e.Source.SourceID] = e.Image
	}
	want := map[string]string{
		"image":  "https://musterstadt.test/i.png",
		"attach": "https://musterstadt.test/a.jpg",
		"inline": "",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: image = %q, want %q", k, got[k], w)
		}
	}
}
