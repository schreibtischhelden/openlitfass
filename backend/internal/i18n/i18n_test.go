package i18n

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// webWith returns a web directory with these catalogues, file name -> JSON.
func webWith(t *testing.T, files map[string]string) string {
	t.Helper()
	web := t.TempDir()
	if err := os.Mkdir(filepath.Join(web, Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(web, Dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return web
}

func TestLookupChain(t *testing.T) {
	for tag, want := range map[string][]string{
		"en-x-pirate": {"en-x-pirate", "en"},
		"de-Latn-AT":  {"de-latn-at", "de-latn", "de", Base},
		"den":         {"den", Base},
		Base:          {Base},
		"":            {Base},
		"../secret":   {Base},
		"de/../../x":  {Base},
	} {
		if got, _ := lookupChain(tag); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v, want %v", tag, got, want)
		}
	}
}

func TestLoadFillsMissingTextsAlongTheChain(t *testing.T) {
	web := webWith(t, map[string]string{
		Base + ".json":      `{"hello":"Hallo","bye":"Tschüss","only":"Nur hier"}`,
		"fr.json":           `{"hello":"Salut","bye":"Au revoir"}`,
		"fr-x-pirate.json":  `{"hello":"Ohé"}`,
		"unrelated-xx.json": `{"hello":"?"}`,
	})
	tests := []struct{ language, locale, hello, bye, only string }{
		{"fr-x-pirate", "fr-x-pirate", "Ohé", "Au revoir", "Nur hier"},
		{"fr-CA", "fr-CA", "Salut", "Au revoir", "Nur hier"},
		{Base + "-AT", Base + "-AT", "Hallo", "Tschüss", "Nur hier"},
		// Without any text of its own the page stays in Base as a whole.
		{"nl", Base, "Hallo", "Tschüss", "Nur hier"},
		{"not a tag", Base, "Hallo", "Tschüss", "Nur hier"},
	}
	for _, tt := range tests {
		t.Run(tt.language, func(t *testing.T) {
			c, err := Load(web, tt.language)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{c.Locale(), c.T("hello"), c.T("bye"), c.T("only")}
			if want := []string{tt.locale, tt.hello, tt.bye, tt.only}; !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestLoadReportsMissingBaseAndBrokenFiles(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no base":         {"fr.json": `{}`},
		"broken language": {Base + ".json": `{}`, "fr.json": `{`},
	} {
		if _, err := Load(webWith(t, files), "fr"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestTexts(t *testing.T) {
	c := &Catalogue{locale: "en", texts: map[string]string{
		"hello": "Hello {name}", "events.one": "{count} event", "events.other": "{count} events", "map.load": "Show", "backend.x": "X",
	}}
	for got, want := range map[string]string{
		c.T("hello", "name", "{name} {count}"): "Hello {name} {count}",
		c.T("hello"):                           "Hello {name}",
		c.T("no.such.key"):                     "no.such.key",
		c.N("events", 0):                       "0 events",
		c.N("events", 1):                       "1 event",
		c.N("events", 2):                       "2 events",
		c.N("no.such.key", 1):                  "no.such.key",
		(*Catalogue)(nil).T("hello"):           "hello",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := slices.Sorted(maps.Keys(c.Page())); !slices.Equal(got, []string{"events.one", "events.other", "hello", "map.load"}) {
		t.Errorf("Page() = %v, want the keys without %s", got, BackendPrefix)
	}
	if got := slices.Sorted(maps.Keys(c.Page("map.", "backend."))); !slices.Equal(got, []string{"map.load"}) {
		t.Errorf(`Page("map.", "backend.") = %v`, got)
	}
}

func TestGermanDates(t *testing.T) {
	c, err := Load(webDir, "de")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2027, time.March, 6, 9, 5, 0, 0, time.UTC)
	for got, want := range map[string]string{
		c.LongDate(day):    "Samstag, 6. März 2027",
		c.ShortDate(day):   "Sa 6.3.",
		c.NumericDate(day): "06.03.2027",
		c.DateAndTime(day): "06.03.2027, 09:05",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestEnglishDates(t *testing.T) {
	c, err := Load(webDir, "en")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2027, time.March, 6, 9, 5, 0, 0, time.UTC)
	for got, want := range map[string]string{
		c.LongDate(day):    "Saturday, 6 March 2027",
		c.ShortDate(day):   "Sat 6/3",
		c.NumericDate(day): "06/03/2027",
		c.DateAndTime(day): "06/03/2027, 09:05",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
