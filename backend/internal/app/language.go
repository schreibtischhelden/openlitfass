package app

import (
	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

// sourceLanguages maps source name -> "language" for the sources that set one.
func sourceLanguages(configs []config.Source) map[string]string {
	languages := map[string]string{}
	for _, c := range configs {
		if c.Language != "" {
			languages[c.Name] = c.Language
		}
	}
	return languages
}

// setLanguages gives the events without a language that of their source, else
// that of the content of the instance (content). source names the source of an
// event.
func setLanguages(events []model.Event, source func(model.Event) string, languages map[string]string, content string) {
	for i := range events {
		if events[i].Language != "" {
			continue
		}
		events[i].Language = content
		if lang, ok := languages[source(events[i])]; ok {
			events[i].Language = lang
		}
	}
}
