package sources

import (
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
)

func TestWindowMonths(t *testing.T) {
	t.Parallel()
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
			now, err := time.ParseInLocation("2006-01-02 15:04", tc.today+" 23:30", testLoc)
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

//nolint:funlen // accepted: over the size or complexity limit, split when next changed
func TestMainURLsMonths(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, testLoc)
	cases := map[string]struct {
		url     string
		forEach config.ForEach
		want    string
		wantErr string
	}{
		"year and month": {
			url:     "https://musterstadt.test/feed/?yr={year}&month={month}",
			forEach: config.ForEach{Var: "months"},
			want:    "https://musterstadt.test/feed/?yr=2026&month=12 https://musterstadt.test/feed/?yr=2027&month=1",
		},
		"zero-padded month in the path": {
			url:     "https://musterstadt.test/programm/{year}/{month2}",
			forEach: config.ForEach{Var: "months"},
			want:    "https://musterstadt.test/programm/2026/12 https://musterstadt.test/programm/2027/01",
		},
		"item is YYYY-MM": {
			url:     "https://musterstadt.test/feed?m={item}&from={today}",
			forEach: config.ForEach{Var: "months"},
			want:    "https://musterstadt.test/feed?m=2026-12&from=2026-12-20 https://musterstadt.test/feed?m=2027-01&from=2026-12-20",
		},
		"as query parameter": {
			url:     "https://musterstadt.test/feed",
			forEach: config.ForEach{Var: "months", Param: "m"},
			want:    "https://musterstadt.test/feed?m=2026-12 https://musterstadt.test/feed?m=2027-01",
		},
		"no month placeholder": {
			url:     "https://musterstadt.test/feed",
			forEach: config.ForEach{Var: "months"},
			wantErr: "needs {year} or {item}",
		},
		"year without forEach months": {
			url:     "https://musterstadt.test/feed?yr={year}",
			wantErr: `need "forEach": {"var": "months"}`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			cfg := config.Source{URL: tc.url, DaysAhead: 20}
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
	t.Parallel()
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
