package sources

import (
	"context"
	"errors"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

// entry is an event as a source lists it: on 1 June 2030 at 19:00.
func entry(title string, change ...func(*model.Event)) model.Event {
	e := model.Event{Title: title, Description: "Text zu " + title, Date: "2030-06-01", StartTime: "19:00"}
	for _, c := range change {
		c(&e)
	}
	return e
}

func withID(id string) func(*model.Event) { return func(e *model.Event) { e.Source.SourceID = id } }
func at(start string) func(*model.Event)  { return func(e *model.Event) { e.StartTime = start } }
func on(date string) func(*model.Event)   { return func(e *model.Event) { e.Date = date } }
func in(place string) func(*model.Event) {
	return func(e *model.Event) { e.Location.Name = place }
}
func image(url string) func(*model.Event) { return func(e *model.Event) { e.Image = url } }

func TestAddTranslationMatchesEntries(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		events, translated []model.Event
		want               []string // titles in the other language, "" for none
	}{
		"same id":                        {[]model.Event{entry("Lesung", withID("7"), at("19:00"))}, []model.Event{entry("Reading", withID("7"), at("20:00"))}, []string{"Reading"}},
		"same id on another date":        {[]model.Event{entry("Lesung", withID("7"))}, []model.Event{entry("Reading", withID("7"), on("2030-06-02"))}, []string{""}},
		"other ids per language":         {[]model.Event{entry("Lesung", withID("7"))}, []model.Event{entry("Reading", withID("8"))}, []string{"Reading"}},
		"only one at that time":          {[]model.Event{entry("Lesung"), entry("Tanz", at("21:00"))}, []model.Event{entry("Dance", at("21:00")), entry("Reading")}, []string{"Reading", "Dance"}},
		"another time":                   {[]model.Event{entry("Lesung")}, []model.Event{entry("Reading", at("20:00"))}, []string{""}},
		"another place":                  {[]model.Event{entry("Lesung", in("Saal"))}, []model.Event{entry("Reading", in("Garden"))}, []string{""}},
		"two at once, by place":          {[]model.Event{entry("Lesung", in("Saal")), entry("Tanz", in("Hof"))}, []model.Event{entry("Dance", in("Hof")), entry("Reading", in("Saal"))}, []string{"Reading", "Dance"}},
		"two at once, by title":          {[]model.Event{entry("ABBA Night"), entry("Tanz")}, []model.Event{entry("Dance"), withText(entry("Abba Night"), "A party")}, []string{"Abba Night", ""}},
		"two at once, by image":          {[]model.Event{entry("Lesung", image("https://a.example/1.jpg")), entry("Tanz", image("https://a.example/2.jpg"))}, []model.Event{entry("Dance", image("https://a.example/2.jpg")), entry("Reading", image("https://a.example/1.jpg"))}, []string{"Reading", "Dance"}},
		"two at once, nothing in common": {[]model.Event{entry("Lesung"), entry("Tanz")}, []model.Event{entry("Reading"), entry("Dance")}, []string{"", ""}},
		"only one of two is translated":  {[]model.Event{entry("Lesung"), entry("Tanz")}, []model.Event{entry("Reading")}, []string{"", ""}},
		"listed twice":                   {[]model.Event{entry("Lesung")}, []model.Event{entry("Reading"), entry("Reading")}, []string{"Reading"}},
		"left in the first language":     {[]model.Event{entry("Lesung")}, []model.Event{entry("Lesung")}, []string{""}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Act
			n := addTranslation(tt.events, tt.translated, "en")

			// Assert
			found := 0
			for i, e := range tt.events {
				if got := e.Translations["en"].Title; got != tt.want[i] {
					t.Errorf("%s: translated title %q, want %q", e.Title, got, tt.want[i])
				}
				if tt.want[i] != "" {
					found++
				}
			}
			if n != found {
				t.Errorf("returned %d, want %d", n, found)
			}
		})
	}
}

func withText(e model.Event, description string) model.Event {
	e.Description = description
	return e
}

func TestTranslationKeepsOnlyALinkOfItsOwn(t *testing.T) {
	t.Parallel()
	link := func(u string) func(*model.Event) { return func(e *model.Event) { e.URL = u } }
	events := []model.Event{entry("Lesung", link("https://a.example/1")), entry("Tanz", at("21:00"), link("https://a.example/2"))}

	addTranslation(events, []model.Event{entry("Reading", link("https://a.example/en/1")), entry("Dance", at("21:00"), link("https://a.example/2"))}, "en")

	if got := events[0].Translations["en"].URL; got != "https://a.example/en/1" {
		t.Errorf("link = %q", got)
	}
	if got := events[1].Translations["en"].URL; got != "" {
		t.Errorf("link = %q, want none: it is that of the event", got)
	}
}

// listSource returns the same events on every fetch.
type listSource struct {
	events []model.Event
	err    error
}

func (listSource) Name() string { return "venue" }

func (s listSource) Fetch(context.Context) ([]model.Event, error) { return s.events, s.err }

type panickingSource struct{ listSource }

func (panickingSource) Fetch(context.Context) ([]model.Event, error) { panic("broken page") }

func TestAFailedLanguageDoesNotFailTheSource(t *testing.T) {
	t.Parallel()
	for name, failing := range map[string]Source{
		"error":      listSource{err: errors.New("status 500")},
		"no events":  listSource{},
		"no dates":   listSource{events: []model.Event{entry("Lecture", on(""))}},
		"panic":      panickingSource{},
		"time limit": &fakeSource{name: "venue", delay: time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			run := runAt(liveClock)
			run.Translations = &TranslationLog{}
			languages := []translation{
				{lang: "fr", src: hardenWithin(failing, 20*time.Millisecond, nil)},
				{lang: "en", src: listSource{events: []model.Event{entry("Reading")}}},
			}

			// Act
			events, err := withTranslations(listSource{events: []model.Event{entry("Lesung")}}, languages, 0, run).Fetch(t.Context())

			// Assert
			if err != nil || len(events) != 1 {
				t.Fatalf("%d events, %v", len(events), err)
			}
			if events[0].Translations["en"].Title != "Reading" || len(events[0].Translations) != 1 {
				t.Errorf("translations = %v", events[0].Translations)
			}
			if got := run.Translations.Failed()["venue"]; len(got) != 1 || got[0] != "fr" || run.Translations.errorsOf("venue")["fr"] == "" {
				t.Errorf("failed languages = %v", got)
			}
		})
	}
}

func TestAFailedSourceAsksForNoTranslation(t *testing.T) {
	t.Parallel()
	asked := false
	en := &fakeSource{name: "venue", fetch: func(context.Context) error { asked = true; return nil }}

	_, err := withTranslations(listSource{err: errors.New("status 500")}, []translation{{lang: "en", src: en}}, 0, runAt(liveClock)).Fetch(t.Context())

	if err == nil || asked {
		t.Errorf("err = %v, translation asked for: %v", err, asked)
	}
}

func TestOnlyLanguagesOfTheSiteAreFetched(t *testing.T) {
	t.Parallel()
	c := config.Source{Name: "venue", Type: "rss", Translated: map[string]config.Source{"en": {Type: "rss"}, "fr": {Type: "rss"}}}
	run := runAt(liveClock)
	run.Languages = []string{"en", "de"}

	all := translationsOf(c, run, time.Second)

	if len(all) != 1 || all[0].lang != "en" || all[0].src.Name() != "venue" {
		t.Errorf("translations = %+v", all)
	}
}

func TestTheLanguageOfASourceIsNotFetchedAsATranslation(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ source, content, want string }{
		"content language": {"", "de-AT", "en"},
		"source language":  {"en-GB", "de", "de"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := config.Source{Name: "venue", Type: "rss", Language: tt.source, Translated: map[string]config.Source{"en": {Type: "rss"}, "de": {Type: "rss"}}}
			run := runAt(liveClock)
			run.Languages, run.ContentLanguage = []string{"en", "de"}, tt.content

			all := translationsOf(c, run, time.Second)

			if len(all) != 1 || all[0].lang != tt.want {
				t.Errorf("translations = %+v, want only %s", all, tt.want)
			}
		})
	}
}
