package sources

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/days"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/strictjson"
)

func TestInboxRepeatOccurrences(t *testing.T) {
	t.Parallel()
	r := inboxRepeat{
		Weekdays:  []string{"sa", "so"},
		From:      "2026-11-01",
		Until:     "2027-03-31",
		Dates:     []string{"2026-12-25", "2027-06-01"},
		Except:    []string{"2026-11-29"},
		DaysAhead: 14,
	}
	// Today is Saturday 2026-11-21; window 21.11.-05.12.
	got, last, err := r.occurrences("2026-11-21", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-11-21", "2026-11-22", "2026-11-28", "2026-12-05"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("dates = %v, want %v", got, want)
	}
	if last != "2027-06-01" {
		t.Errorf("last = %s, want 2027-06-01 (latest of until and dates)", last)
	}
}

func TestInboxRepeatErrors(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]inboxRepeat{
		"no days or dates":   {},
		"weekdays w/o range": {Weekdays: []string{"mo"}},
		"unknown weekday":    {Weekdays: []string{"montag"}, From: "2026-01-01", Until: "2026-12-31"},
		"bad except":         {Dates: []string{"2026-12-01"}, Except: []string{"1.12."}},
	} {
		if _, _, err := r.occurrences("2026-11-21", nil); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestInboxRepeatFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := `{
	  "title": "Hof geöffnet",
	  "startTime": "09:00", "endTime": "16:30",
	  "location": { "name": "Hof" },
	  "repeat": { "weekdays": ["mo", "di"], "from": "2000-01-03", "until": "2099-12-31", "daysAhead": 7 }
	}`
	if err := os.WriteFile(filepath.Join(dir, "hof.json"), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	// An expired repeating file is removed.
	old := `{ "title": "Alt", "repeat": { "dates": ["2000-01-01"] } }`
	if err := os.WriteFile(filepath.Join(dir, "alt.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	evs, err := newInboxSource(dir, "", testClock, nil).Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// 8 days (today..today+7) contain exactly 2 Mondays or Tuesdays... at
	// least 2, at most 3 occurrences depending on today's weekday.
	if len(evs) < 2 || len(evs) > 3 {
		t.Fatalf("got %d events, want 2-3", len(evs))
	}
	seen := map[string]bool{}
	for _, e := range evs {
		d, _ := time.Parse("2006-01-02", e.Date)
		if wd := d.Weekday(); wd != time.Monday && wd != time.Tuesday {
			t.Errorf("event on %s (%s)", e.Date, wd)
		}
		if e.StartTime != "09:00" || e.Price.Known() || e.Source.SourceID != "hof@"+e.Date {
			t.Errorf("event = %+v", e)
		}
		if seen[e.Source.SourceID] {
			t.Errorf("duplicate id %s", e.Source.SourceID)
		}
		seen[e.Source.SourceID] = true
	}
	if _, err := os.Stat(filepath.Join(dir, "alt.json")); err == nil {
		t.Error("expired repeat file should be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "hof.json")); err != nil {
		t.Error("running repeat file must stay")
	}
}

func TestInboxPriceNormalized(t *testing.T) {
	t.Parallel()
	// Arrange: an inbox file that sets both kinds and a door price of 0.
	data := []byte(`{"title":"Konzert","date":"2030-05-01","price":{"amount":9,"advance":11.34,"door":0}}`)

	// Act
	ev, err := parseInboxEvent(data, "konzert.json", time.Date(2030, 4, 1, 0, 0, 0, 0, time.UTC))

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	p := ev.Price
	if p.Free || p.Amount != nil || p.Door != nil || p.Advance == nil || *p.Advance != 11.34 {
		t.Errorf("price = %+v, want only advance 11.34", p)
	}
}

var testLists = days.Lists{
	"ostern":    {"easter-2", "easter", "easter+1"},
	"feiertage": {"12-25", "12-26", "ostern"},
}

func TestInboxRepeatPatterns(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		r     inboxRepeat
		today string
		want  []string
		last  string
	}{
		"open end, yearly and monthly exceptions": {
			r:     inboxRepeat{Weekdays: []string{"di", "fr"}, From: "2026-11-01", Except: []string{"feiertage", "*-22"}, DaysAhead: 10},
			today: "2026-12-20", // Tue 22 (*-22), Fri 25 (12-25), Tue 29
			want:  []string{"2026-12-29"},
			last:  neverExpires,
		},
		"easter days left out": {
			r:     inboxRepeat{Weekdays: []string{"mo", "fr"}, From: "2027-01-01", Until: "2027-12-31", Except: []string{"ostern"}, DaysAhead: 10},
			today: "2027-03-20", // Mon 22, Good Friday 26, Easter Monday 29
			want:  []string{"2027-03-22"},
			last:  "2027-12-31",
		},
		"holidays added to weekends": {
			r:     inboxRepeat{Weekdays: []string{"sa", "so"}, From: "2026-10-01", Until: "2027-09-30", Dates: []string{"feiertage"}, DaysAhead: 10},
			today: "2026-12-20",
			want:  []string{"2026-12-20", "2026-12-25", "2026-12-26", "2026-12-27"},
			last:  neverExpires, // "feiertage" recurs every year
		},
		"season across the turn of the year": {
			r:     inboxRepeat{Weekdays: []string{"sa"}, From: "10-01", Until: "03-31", DaysAhead: 14},
			today: "2027-03-27",
			want:  []string{"2027-03-27"},
			last:  neverExpires,
		},
		"season within a year": {
			r:     inboxRepeat{Weekdays: []string{"sa"}, From: "04-01", Until: "09-30", DaysAhead: 14},
			today: "2027-03-27",
			want:  []string{"2027-04-03", "2027-04-10"},
			last:  neverExpires,
		},
		"single dates only": {
			r:     inboxRepeat{Dates: []string{"2026-12-24", "2027-01-10"}, DaysAhead: 10},
			today: "2026-12-20",
			want:  []string{"2026-12-24"},
			last:  "2027-01-10",
		},
	} {
		got, last, err := tc.r.occurrences(tc.today, testLists)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: dates = %v, want %v", name, got, tc.want)
		}
		if last != tc.last {
			t.Errorf("%s: last = %s, want %s", name, last, tc.last)
		}
	}
}

func TestInboxRepeatPatternErrors(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]inboxRepeat{
		"unknown list":         {Dates: []string{"ferien"}},
		"season without until": {Weekdays: []string{"sa"}, From: "04-01"},
		"season mixed":         {Weekdays: []string{"sa"}, From: "04-01", Until: "2027-09-30"},
		"bad until":            {Weekdays: []string{"sa"}, From: "2027-04-01", Until: "30.09."},
	} {
		if _, _, err := r.occurrences("2026-11-21", testLists); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestInboxOpenEndedFileStays(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	inbox := filepath.Join(root, "inbox")
	if err := os.Mkdir(inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	holidays := filepath.Join(root, "holidays.json")
	if err := os.WriteFile(holidays, []byte(`{"feiertage": ["12-25", "easter"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Started long ago, no "until": must neither expire nor be removed.
	file := `{ "title": "Markt", "repeat": { "weekdays": ["mo","di","mi","do","fr","sa","so"], "from": "2000-01-01", "except": ["feiertage"], "daysAhead": 3 } }`
	if err := os.WriteFile(filepath.Join(inbox, "markt.json"), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}

	evs, err := newInboxSource(inbox, holidays, testClock, nil).Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 2 {
		t.Errorf("got %d events, want at least 2 of 4 days", len(evs))
	}
	if _, err := os.Stat(filepath.Join(inbox, "markt.json")); err != nil {
		t.Error("open-ended repeat file must stay")
	}

	if err := os.WriteFile(holidays, []byte(`{"feiertage": ["weihnachten"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newInboxSource(inbox, holidays, testClock, nil).Fetch(t.Context()); err == nil {
		t.Error("a broken holidays.json should fail the source")
	}
}

func TestInboxLogsMissingAndEmptyDirectory(t *testing.T) {
	// Arrange
	root := t.TempDir()
	empty := filepath.Join(root, "inbox")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(root, "no-inbox")
	var buf bytes.Buffer
	logger := logging.New(&buf, logging.FormatText, logging.LevelDebug)

	// Act
	_, errMissing := newInboxSource(missing, "", testClock, logger).Fetch(t.Context())
	_, errEmpty := newInboxSource(empty, "", testClock, logger).Fetch(t.Context())

	// Assert
	if errMissing != nil || errEmpty != nil {
		t.Fatalf("errors = %v, %v; want none", errMissing, errEmpty)
	}
	for _, want := range []string{
		`level=WARN msg="inbox directory does not exist, no inbox events" dir=` + missing,
		`level=INFO msg="inbox loaded" dir=` + empty + " events=0",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log = %q, want %q", buf.String(), want)
		}
	}
}

func TestInboxRefusesUnknownFields(t *testing.T) {
	for name, file := range map[string]string{
		"top level":       `{"title":"Hof","date":"2099-01-01","startime":"09:00"}`,
		"nested":          `{"title":"Hof","date":"2099-01-01","location":{"nme":"Hof"}}`,
		"in repeat":       `{"title":"Hof","repeat":{"weekdays":["mo"],"from":"2000-01-03","until":"2099-12-31","dayAhead":7}}`,
		"snake case name": `{"title":"Hof","date":"2099-01-01","ticket_required":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			dir := t.TempDir()
			path := filepath.Join(dir, "hof.json")
			if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
				t.Fatal(err)
			}
			logger, buf := captureLog()

			// Act
			evs, err := newInboxSource(dir, "", testClock, logger).Fetch(t.Context())

			// Assert: the file is left in place and gives no event
			if err != nil || len(evs) != 0 {
				t.Errorf("events = %v, err = %v; want none", evs, err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Errorf("file removed: %v", err)
			}
			if got := buf.String(); !strings.Contains(got, `level=ERROR msg="inbox file invalid, left in place: fix and re-commit" file=`+path) || !strings.Contains(got, "unknown field") {
				t.Errorf("log = %q, want an error line with the file and unknown field", got)
			}
		})
	}
}

func TestInboxKnownFieldsStillLoad(t *testing.T) {
	// Arrange: the fields the inbox doc lists, plus the ones that are
	// ignored if present.
	dir := t.TempDir()
	file := `{"id":"x","source":"y","lastSeen":"2026-01-01","title":"Hof","date":"2099-01-01","startTime":"09:00","endTime":"10:00",
	  "location":{"name":"Hof"},"price":{"free":true},"organizer":"o","url":"https://musterstadt.test","ticketRequired":true,"familyFriendly":true}`
	if err := os.WriteFile(filepath.Join(dir, "hof.json"), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	evs, err := newInboxSource(dir, "", testClock, nil).Fetch(t.Context())

	// Assert
	if err != nil || len(evs) != 1 {
		t.Errorf("events = %v, err = %v; want one", evs, err)
	}
}

func TestExampleInboxHasNoUnknownFields(t *testing.T) {
	files, err := filepath.Glob("../../../example-instance/inbox/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no example inbox files found: %v", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := strictjson.Check(data, &inboxFile{}); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// A typo in "daysAhead" must not make the file expand into millions of
// dates.
func TestInboxRepeatCapsDaysAhead(t *testing.T) {
	t.Parallel()
	// Arrange
	dir := t.TempDir()
	file := `{"title": "Markt", "repeat": {"weekdays": ["mo","di","mi","do","fr","sa","so"], "from": "2000-01-01", "daysAhead": 100000000}}`
	if err := os.WriteFile(filepath.Join(dir, "markt.json"), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder

	// Act
	evs, err := newInboxSource(dir, "", testClock, slog.New(slog.NewTextHandler(&log, nil))).Fetch(t.Context())

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if want := maxRepeatDaysAhead + 1; len(evs) != want {
		t.Errorf("got %d events, want %d (today and the next %d days)", len(evs), want, maxRepeatDaysAhead)
	}
	if !strings.Contains(log.String(), "daysAhead") || !strings.Contains(log.String(), "markt.json") {
		t.Errorf("want a warning that names the file:\n%s", log.String())
	}
}

func TestInboxEventMayNameItsLanguage(t *testing.T) {
	t.Parallel()
	for lang, wantErr := range map[string]string{"en-GB": "", "English": `language: want a language tag such as "en", "de" or "de-AT", got "English"`} {
		ev, err := parseInboxEvent([]byte(`{"title":"Quiz","date":"2030-05-01","language":"`+lang+`","descriptionLanguage":"fr"}`), "quiz.json", time.Date(2030, 4, 1, 0, 0, 0, 0, time.UTC))

		if wantErr != "" {
			if err == nil || err.Error() != wantErr {
				t.Errorf("%s: err = %v, want %s", lang, err, wantErr)
			}
			continue
		}
		if err != nil || ev.Language != lang || ev.DescriptionLanguage != "" {
			t.Errorf("got %+v, %v", ev, err)
		}
	}
}
