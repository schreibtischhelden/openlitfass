package categories

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

func writeCats(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "categories.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadGroups(t *testing.T) {
	c, err := Load(writeCats(t, `{"fallback":"X","categories":[
	  {"name":"Kultur","icon":["M0 0"]},
	  {"name":"Kino","icon":["M0 0"],"group":"Kultur"},
	  {"name":"X","icon":["M0 0"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	entries := c.Build(nil, nil)
	if entries[1].Name != "Kino" || entries[1].Group != "Kultur" || entries[0].Group != "" {
		t.Errorf("entries = %+v", entries)
	}
}

func TestLoadGroupErrors(t *testing.T) {
	for name, body := range map[string]string{
		"unknown group": `{"fallback":"X","categories":[{"name":"Kino","icon":["M"],"group":"Kultur"},{"name":"X","icon":["M"]}]}`,
		"self":          `{"fallback":"X","categories":[{"name":"Kino","icon":["M"],"group":"Kino"},{"name":"X","icon":["M"]}]}`,
		"nested":        `{"fallback":"X","categories":[{"name":"A","icon":["M"]},{"name":"B","icon":["M"],"group":"A"},{"name":"C","icon":["M"],"group":"B"},{"name":"X","icon":["M"]}]}`,
	} {
		if _, err := Load(writeCats(t, body)); err == nil || !strings.Contains(err.Error(), "group") {
			t.Errorf("%s: err = %v, want a group error", name, err)
		}
	}
}

func TestApplyAttributesFamilyFriendly(t *testing.T) {
	// Arrange
	c, err := Load(writeCats(t, `{"fallback":"X","categories":[
	  {"name":"Familie","icon":["M0 0"],"familyFriendly":true},
	  {"name":"X","icon":["M0 0"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	events := []model.Event{
		{Title: "main", Category: "Familie"},
		{Title: "listed", Category: "X", Categories: []string{"X", "Familie"}},
		{Title: "other", Category: "X"},
		{Title: "already", Category: "X", FamilyFriendly: true},
	}

	// Act
	c.ApplyAttributes(events)

	// Assert
	for i, want := range []bool{true, true, false, true} {
		if events[i].FamilyFriendly != want {
			t.Errorf("%s: familyFriendly = %v, want %v", events[i].Title, events[i].FamilyFriendly, want)
		}
	}
}

func limitTestConfig() Config {
	return Config{
		Registry: map[string][]string{"Musik": {"M0 0"}, "Sonstiges": {"M0 0"}},
		Order:    []string{"Musik", "Sonstiges"},
		Fallback: "Sonstiges",
	}
}

func TestLimitNewMovesFurtherCategoriesToTheFallback(t *testing.T) {
	// Arrange: two categories of the registry and four the source brings.
	events := []model.Event{
		{Category: "Musik", Categories: []string{"Musik", "Neu 1"}},
		{Category: "Neu 1"},
		{Category: "Neu 2", Categories: []string{"Neu 2", "Neu 3", "Musik", "Neu 1"}},
		{Category: "Neu 3"},
		{Category: "Neu 4", Categories: []string{"Neu 4"}},
		{Category: ""},
	}

	// Act
	limitTestConfig().LimitNew("test", events, 2, nil)

	// Assert: "Neu 1" and "Neu 2" stay, the others go.
	var got []string
	for _, e := range events {
		got = append(got, e.Category+" ["+strings.Join(e.Categories, ",")+"]")
	}
	want := []string{"Musik [Musik,Neu 1]", "Neu 1 []", "Neu 2 [Neu 2,Musik,Neu 1]", "Sonstiges []", "Sonstiges []", " []"}
	if strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestBuildLogsNewCategoriesInOneLine(t *testing.T) {
	// Arrange
	var buf strings.Builder
	logger := logging.New(&buf, logging.FormatText, logging.LevelDebug)
	var events []model.Event
	for i := 0; i < 30; i++ {
		events = append(events, model.Event{Category: fmt.Sprintf("Neu %02d", i)})
	}

	// Act
	entries := limitTestConfig().Build(events, logger)

	// Assert
	if len(entries) != 32 {
		t.Errorf("got %d entries, want 2 of the registry and 30 new ones", len(entries))
	}
	out := buf.String()
	if strings.Count(out, "\n") != 1 || !strings.Contains(out, "count=30") || !strings.Contains(out, "Neu 19 and 10 more") {
		t.Errorf("want one line that names the first 20 of 30 categories, got:\n%s", out)
	}
}

func TestLoadRefusesUnknownFields(t *testing.T) {
	for name, tc := range map[string]struct{ body, field string }{
		"top level": {`{"fallback":"X","fallbak":"Y","categories":[{"name":"X","icon":["M"]}]}`, `"fallbak"`},
		"category":  {`{"fallback":"X","categories":[{"name":"X","icon":["M"],"grup":"Kultur"}]}`, `"categories[0].grup"`},
	} {
		_, err := Load(writeCats(t, tc.body))
		if err == nil || !strings.Contains(err.Error(), "unknown field") || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("%s: err = %v, want an unknown field error naming %s", name, err, tc.field)
		}
	}
}

func TestAssignFallback(t *testing.T) {
	cfg := Config{Fallback: "Sonstiges"}
	for name, tc := range map[string]struct {
		cfg        Config
		category   string
		categories []string
		want       string
		wantList   []string
	}{
		"none":               {cfg: cfg, want: "Sonstiges"},
		"spaces only":        {cfg: cfg, category: " \t ", want: "Sonstiges"},
		"only blank entries": {cfg: cfg, categories: []string{"", "  "}, want: "Sonstiges"},
		"blank entry":        {cfg: cfg, category: "Kino", categories: []string{" ", "Kino"}, want: "Kino", wantList: []string{"Kino"}},
		"given":              {cfg: cfg, category: "Kino", categories: []string{"Kino"}, want: "Kino", wantList: []string{"Kino"}},
		"no fallback":        {cfg: Config{}, category: " ", categories: []string{""}, want: " ", wantList: []string{""}},
	} {
		events := []model.Event{{Category: tc.category, Categories: tc.categories}}
		tc.cfg.AssignFallback(events)
		e := events[0]
		if e.Category != tc.want || !reflect.DeepEqual(e.Categories, tc.wantList) || e.FamilyFriendly {
			t.Errorf("%s: event = %q %#v, family-friendly %t; want %q %#v", name, e.Category, e.Categories, e.FamilyFriendly, tc.want, tc.wantList)
		}
	}
}

func TestAssignFallbackFamilyFriendly(t *testing.T) {
	// Arrange
	c := Config{Fallback: "Familie", FamilyFriendly: map[string]bool{"Familie": true}}
	events := []model.Event{{Title: "none"}, {Title: "own", Category: "Kino"}}

	// Act
	c.AssignFallback(events)

	// Assert
	if !events[0].FamilyFriendly || events[1].FamilyFriendly {
		t.Errorf("events = %+v", events)
	}
}

func TestClearFallback(t *testing.T) {
	// Arrange
	c := Config{Fallback: "Sonstiges"}
	events := []model.Event{
		{Title: "assigned", Category: "Sonstiges"},
		{Title: "given", Category: "Sonstiges", Categories: []string{"Sonstiges"}},
		{Title: "other", Category: "Kino"},
	}

	// Act
	c.ClearFallback(events)

	// Assert
	for i, want := range []string{"", "Sonstiges", "Kino"} {
		if events[i].Category != want {
			t.Errorf("%s: category = %q, want %q", events[i].Title, events[i].Category, want)
		}
	}
}
