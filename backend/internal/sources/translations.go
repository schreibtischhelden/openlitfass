package sources

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// TranslationLog collects which languages of which sources failed in a run
// (config.Source.Translations). Safe for concurrent use.
type TranslationLog struct {
	mu     sync.Mutex
	errs   map[string]map[string]string // source -> language -> error
	failed map[string][]string
}

func (l *TranslationLog) record(source, lang string, err error) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.errs == nil {
		l.errs, l.failed = map[string]map[string]string{}, map[string][]string{}
	}
	if l.errs[source] == nil {
		l.errs[source] = map[string]string{}
	}
	l.errs[source][lang] = err.Error()
	if reason := httpfetch.BlockReason(err); reason == "" || reason == httpfetch.BlockRateLimit {
		l.failed[source] = append(l.failed[source], lang)
	}
}

// errorsOf returns the errors of a source by language, nil without any.
func (l *TranslationLog) errorsOf(source string) map[string]string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.errs[source]
}

// Failed returns the languages per source whose earlier translations stay
// valid: those that failed, but not over an opt-out of the publisher.
func (l *TranslationLog) Failed() map[string][]string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.failed
}

// translation is a source as it is read in a further language.
type translation struct {
	lang string
	src  Source
}

// translationsOf builds the sources of the other languages of c that the site
// offers (run.Languages), each with the time limit timeout (0: none).
func translationsOf(c config.Source, run Run, timeout time.Duration) []translation {
	var all []translation
	for _, lang := range run.Languages {
		if langtag.Same(lang, cmp.Or(c.Language, run.ContentLanguage)) {
			continue
		}
		t, ok := c.Translated[lang]
		if !ok {
			continue
		}
		t.Name = c.Name
		src := newTypedSource(t, run)
		if usesSteps(&t) {
			src = newStepSource(t, newTypedSource, run)
		}
		if src != nil {
			all = append(all, translation{lang: lang, src: hardenWithin(src, timeout, run.logger())})
		}
	}
	return all
}

// withTranslations fetches the further languages of a source after the source
// itself and adds their texts to its events (addTranslation). It works on the
// events as the publisher lists them, before any filter. A language that fails
// is logged and recorded in run.Translations; the source does not fail over it.
// delay is the pause the source keeps between two requests.
func withTranslations(inner Source, translations []translation, delay time.Duration, run Run) Source {
	if len(translations) == 0 {
		return inner
	}
	return &translatedSource{Source: inner, translations: translations, delay: delay, failures: run.Translations, log: run.logger()}
}

type translatedSource struct {
	Source
	translations []translation
	delay        time.Duration
	failures     *TranslationLog
	log          *slog.Logger
}

func (s *translatedSource) Fetch(ctx context.Context) ([]model.Event, error) {
	events, err := s.Source.Fetch(ctx)
	if err != nil || len(events) == 0 {
		return events, err
	}
	for _, t := range s.translations {
		err := httpfetch.Sleep(ctx, s.delay)
		var translated []model.Event
		if err == nil {
			translated, err = t.src.Fetch(ctx)
		}
		listed := len(translated)
		translated = slices.DeleteFunc(translated, func(e model.Event) bool { return e.Date == "" || e.Title == "" })
		switch {
		case err != nil:
		case listed == 0:
			err = errors.New("no events")
		case len(translated) == 0:
			err = fmt.Errorf("none of %d events has a title and a valid date", listed)
		}
		if err != nil {
			s.log.Warn("translation failed, the events are kept without it", slog.String("source", s.Name()), slog.String("language", t.lang), logging.Err(err))
			s.failures.record(s.Name(), t.lang, err)
			continue
		}
		n := addTranslation(events, translated, t.lang)
		s.log.Info("translation fetched", slog.String("source", s.Name()), slog.String("language", t.lang), slog.Int("events", listed), slog.Int("usable", len(translated)), slog.Int("translated", n))
	}
	return events, nil
}

// addTranslation gives each of events its text from translated, the same
// source read in the language lang, and returns how many got one. Two entries
// are the same event if they have
//
//  1. the same id at the source and the same date, or else
//  2. the same date, start time and place, with exactly one such entry in each
//     language; among several, those with the same title or the same image, if
//     again only one in each language has it.
//
// Everything else stays untranslated: a missing translation is better than
// the text of another event.
func addTranslation(events, translated []model.Event, lang string) int {
	matches := matchByID(events, translated)
	taken := make(map[int]bool, len(matches))
	for _, t := range matches {
		taken[t] = true
	}
	own, other := map[string][]int{}, map[string][]int{}
	for i := range events {
		if _, ok := matches[i]; !ok {
			addToSlot(own, events, i)
		}
	}
	for i := range translated {
		if !taken[i] {
			addToSlot(other, translated, i)
		}
	}
	for slot, candidates := range own {
		for _, i := range candidates {
			if t, ok := matchInSlot(events, candidates, translated, other[slot], i); ok {
				matches[i] = t
			}
		}
	}

	n := 0
	for i, t := range matches {
		if text, ok := translationOf(&events[i], &translated[t]); ok {
			if events[i].Translations == nil {
				events[i].Translations = map[string]model.Translation{}
			}
			events[i].Translations[lang] = text
			n++
		}
	}
	return n
}

// matchByID maps the index of an event to that of its translation with the
// same id and date.
func matchByID(events, translated []model.Event) map[int]int {
	byID := map[string]int{}
	for i, t := range translated {
		if t.Source.SourceID != "" {
			byID[t.Source.SourceID+"|"+t.Date] = i
		}
	}
	matches := map[int]int{}
	for i, e := range events {
		if e.Source.SourceID == "" {
			continue
		}
		if t, ok := byID[e.Source.SourceID+"|"+e.Date]; ok {
			matches[i] = t
		}
	}
	return matches
}

// addToSlot adds events[i] to those of its date and start time. An entry the
// publisher lists twice counts once.
func addToSlot(slots map[string][]int, events []model.Event, i int) {
	e := &events[i]
	slot := e.Date + "|" + e.StartTime
	for _, j := range slots[slot] {
		if o := &events[j]; o.Title == e.Title && o.Description == e.Description && samePlace(o, e) {
			return
		}
	}
	slots[slot] = append(slots[slot], i)
}

// matchInSlot finds the translation of events[i] among the entries of its date
// and start time, own in its own language and other in the further one.
func matchInSlot(events []model.Event, own []int, translated []model.Event, other []int, i int) (int, bool) {
	e := &events[i]
	in := func(all []model.Event, of []int, is func(*model.Event) bool) (found []int) {
		for _, j := range of {
			if samePlace(e, &all[j]) && is(&all[j]) {
				found = append(found, j)
			}
		}
		return found
	}
	for _, is := range []func(*model.Event) bool{
		func(*model.Event) bool { return true },
		func(o *model.Event) bool { return model.NormalizeTitle(o.Title) == model.NormalizeTitle(e.Title) },
		func(o *model.Event) bool { return e.Image != "" && o.Image == e.Image },
	} {
		if t := in(translated, other, is); len(t) == 1 && len(in(events, own, is)) == 1 {
			return t[0], true
		}
	}
	return 0, false
}

// samePlace reports whether nothing speaks against two entries of one source
// being at the same place. Its name may be translated, its address is not.
func samePlace(a, b *model.Event) bool {
	if a.Location.Address != "" && a.Location.Address == b.Location.Address {
		return true
	}
	if a.Place != "" && a.Place == b.Place {
		return true
	}
	na, nb := model.NormalizeTitle(a.Location.Name), model.NormalizeTitle(b.Location.Name)
	return na == "" || nb == "" || na == nb
}

// translationOf returns the texts of t as a translation of e; false if the
// publisher left the entry in the language of e.
func translationOf(e, t *model.Event) (model.Translation, bool) {
	title, description := strings.TrimSpace(t.Title), strings.TrimSpace(t.Description)
	isSame := (title == "" || title == strings.TrimSpace(e.Title)) &&
		(description == "" || description == strings.TrimSpace(e.Description))
	if isSame {
		return model.Translation{}, false
	}
	text := model.Translation{Title: title, Description: description}
	if t.URL != e.URL {
		text.URL = t.URL
	}
	return text, true
}
