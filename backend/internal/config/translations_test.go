package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const translatedSourceFile = `{
  "type": "html", "url": "https://venue.example/programm/", "itemSelector": "li", "daysAhead": 30,
  "steps": [{"url": "https://venue.example/a", "collect": {"ids": {"selector": "a", "attr": "id"}}}],
  "extract": {"title": "h3", "time": {"selector": "p", "regex": "(\\d+:\\d+)", "all": true}},
  "mapping": {"title": {"path": "title"}, "start": {"path": "time", "format": "15:04"}},
  "translations": {"en": {
    "url": "https://venue.example/en/programme/",
    "steps": [{"url": "https://venue.example/b", "collect": {"ids": {"selector": "b"}}}],
    "extract": {"time": {"selector": "i"}},
    "mapping": {"start": {"format": "3:04 pm"}}
  }}
}`

func TestParseSourceLaysATranslationOverTheSource(t *testing.T) {
	t.Parallel()
	// Act
	c, err := ParseSource([]byte(translatedSourceFile), nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	en := c.Translated["en"]
	if en.URL != "https://venue.example/en/programme/" || en.ItemSelector != "li" || en.DaysAhead != 30 {
		t.Errorf("url %q, itemSelector %q, daysAhead %d", en.URL, en.ItemSelector, en.DaysAhead)
	}
	if en.Extract["time"] != (ExtractRule{Selector: "i"}) || en.Extract["title"] != (ExtractRule{Selector: "h3"}) {
		t.Errorf("extract = %+v", en.Extract)
	}
	if en.Mapping.Start.Path != "time" || en.Mapping.Start.Format != "3:04 pm" || en.Mapping.Title.Path != "title" {
		t.Errorf("mapping = %+v", en.Mapping)
	}
	if got := en.Steps[0].Collect["ids"]; len(en.Steps) != 1 || got != (CollectRule{Selector: "b"}) {
		t.Errorf("steps = %+v, want those of the translation only", en.Steps)
	}
	if c.URL != "https://venue.example/programm/" || c.Mapping.Start.Format != "15:04" || !c.Extract["time"].All {
		t.Errorf("the source itself changed: %+v", c)
	}
}

func TestParseSourceGivesThePresetTheParamsOfATranslation(t *testing.T) {
	t.Parallel()
	// Act
	c, err := ParseSource([]byte(`{"preset": "infomax",
	  "params": {"host": "events.example", "permalink": "stadt", "widgetToken": "x"},
	  "translations": {"en": {"params": {"language": "en"}}}}`), nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.URL, "/stadt/de/") || !strings.Contains(c.Translated["en"].URL, "/stadt/en/") {
		t.Errorf("url %q, in English %q", c.URL, c.Translated["en"].URL)
	}
}

func TestParseSourceRefusesTranslations(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ source, want string }{
		"unknown field":  {`{"type":"rss","translations":{"en":{"adress":"x"}}}`, "translations.en.adress"},
		"language":       {`{"type":"rss","translations":{"en-GB":{"url":"https://a.example"}}}`, `"en-GB"`},
		"params":         {`{"type":"rss","translations":{"en":{"params":{"a":"b"}}}}`, `without a "preset"`},
		"other instance": {`{"type":"openlitfass","url":"https://a.example","translations":{"en":{}}}`, "not supported"},
		"credentials":    {`{"type":"rss","url":"https://a.example","authEnv":"OL_AUTH_X","translations":{"en":{"url":"http://a.example"}}}`, "https"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseSource([]byte(tt.source), nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want one with %s", err, tt.want)
			}
		})
	}
}

func TestRecordAttemptKeepsTranslationsAndTheirErrors(t *testing.T) {
	t.Parallel()
	// Arrange
	path := filepath.Join(t.TempDir(), "venue.json")
	if err := os.WriteFile(path, []byte(translatedSourceFile), 0o600); err != nil {
		t.Fatal(err)
	}

	// Act
	_, err := RecordAttempt(path, nil, map[string]string{"en": "status 404"})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseSource(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status.TranslationErrors["en"] != "status 404" || c.Status.LastSuccess == "" || c.Status.LastError != "" {
		t.Errorf("status = %+v", c.Status)
	}
	if c.Translated["en"].Mapping.Start.Format != "3:04 pm" || strings.Contains(string(data), "Translated") {
		t.Errorf("file = %s", data)
	}
}

func TestParseSourceChecksItsLanguage(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ fields, want string }{
		"a tag":              {`"language":"de-AT","translations":{"en":{}}`, ""},
		"no tag":             {`"language":"German"`, `language: want a language tag such as "en", "de" or "de-AT", got "German"`},
		"also a translation": {`"language":"en-GB","translations":{"en":{}}`, `translations.en: "en-GB" is already the language of the source`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseSource([]byte(`{"name":"venue","type":"rss","url":"https://venue.example",`+tt.fields+`}`), nil)

			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tt.want {
				t.Errorf("err = %q, want %q", got, tt.want)
			}
		})
	}
}
