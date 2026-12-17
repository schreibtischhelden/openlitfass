package days

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestEasterSunday(t *testing.T) {
	for year, want := range map[int]string{
		2024: "2024-03-31", 2025: "2025-04-20", 2026: "2026-04-05",
		2027: "2027-03-28", 2038: "2038-04-25", 2285: "2285-03-22",
	} {
		if got := easterSunday(year).Format("2006-01-02"); got != want {
			t.Errorf("easter %d = %s, want %s", year, got, want)
		}
	}
}

func TestParseDayPattern(t *testing.T) {
	for _, ok := range []string{"2027-05-06", "12-25", "02-29", "*-01", "*-31", "easter", "easter+39", "easter-2"} {
		if _, err := ParsePattern(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "1.12.", "13-01", "12-32", "*-1", "*-32", "easter+", "easter+x", "eastern", "2027-02-30", "feiertage"} {
		if _, err := ParsePattern(bad); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
}

func TestPatternDateAndMonthDay(t *testing.T) {
	for in, want := range map[string]struct {
		date   string
		once   bool
		month  time.Month
		day    int
		yearly bool
	}{
		"2027-05-06": {date: "2027-05-06", once: true},
		"12-25":      {month: time.December, day: 25, yearly: true},
		"*-01":       {},
		"easter+1":   {},
	} {
		// Arrange
		p, err := ParsePattern(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}

		// Act
		date, once := p.Date()
		month, day, yearly := p.MonthDay()

		// Assert
		if date != want.date || once != want.once {
			t.Errorf("%q: Date() = %q, %v, want %q, %v", in, date, once, want.date, want.once)
		}
		if month != want.month || day != want.day || yearly != want.yearly {
			t.Errorf("%q: MonthDay() = %v, %d, %v, want %v, %d, %v", in, month, day, yearly, want.month, want.day, want.yearly)
		}
	}
}

func TestLoadDayLists(t *testing.T) {
	dir := t.TempDir()
	write := func(content string) string {
		path := filepath.Join(dir, "holidays.json")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	if lists, err := LoadLists(filepath.Join(dir, "missing.json")); err != nil || lists != nil {
		t.Errorf("missing file: lists=%v err=%v, want none", lists, err)
	}
	lists, err := LoadLists(write(`{"ostern": ["easter-2", "easter+1"], "feiertage": ["01-01", "ostern"], "kuchen": ["*-01"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := lists.Expand([]string{"feiertage"}); len(got) != 3 {
		t.Errorf("feiertage expands to %d days, want 3", len(got))
	}

	for name, content := range map[string]string{
		"invalid json":  `{"ostern": "easter"}`,
		"cycle":         `{"a": ["b"], "b": ["a"]}`,
		"unknown entry": `{"feiertage": ["weihnachten"]}`,
		"name is a day": `{"easter": ["easter-2"]}`,
	} {
		if _, err := LoadLists(write(content)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestHolidayDates(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "holidays.json")
	if err := os.WriteFile(path, []byte(`{"ostern":["easter-2","easter+1"],"feiertage":["01-01","12-25","ostern"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	// Act
	got, err := HolidayDates(path, "feiertage", from, to)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-01-01", "2026-04-03", "2026-04-06", "2026-12-25"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, err := HolidayDates(path, "ferien", from, to); err == nil {
		t.Error("an unknown list should be an error")
	}
}
