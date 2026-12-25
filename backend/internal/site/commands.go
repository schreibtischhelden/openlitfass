package site

import (
	"fmt"
	"maps"

	"openlitfass/backend/internal/i18n"
)

// commandKeys are the catalogue keys of the words for the commands of the
// search field ("/events category:sport"), by the names web/js/lib/commands.js
// knows them by. Events and places are missing here: they have the words of
// the addresses (Dirs).
var commandKeys = map[string]string{
	"saved":    "backend.command.saved",
	"about":    "backend.command.about",
	"settings": "backend.command.settings",

	"location": "backend.command.location",
	"category": "backend.command.category",
	"feature":  "backend.command.feature",
	"period":   "backend.command.period",

	"free":         "backend.command.free",
	"family":       "backend.command.family",
	"ticket":       "backend.command.ticket",
	"registration": "backend.command.registration",

	"today":   "backend.command.today",
	"weekend": "backend.command.weekend",
	"week":    "backend.command.week",
}

// commandWords are the words of one language.
type commandWords struct {
	Lang  string            `json:"lang"`
	Words map[string]string `json:"words"`
}

// commandsOf returns the words the commands understand on every page of the
// site: those of the language of the instance, then the English ones. A
// language without a catalogue has English words already.
func commandsOf(webDir string, def siteLanguage) ([]commandWords, error) {
	texts, err := i18n.Load(webDir, i18n.Base)
	if err != nil {
		return nil, err
	}
	dirs, err := dirsOf(texts)
	if err != nil {
		return nil, fmt.Errorf("commands: %w", err)
	}
	own, english := wordsOf(def.texts, def.Dirs), wordsOf(texts, dirs)
	if maps.Equal(own, english) {
		return []commandWords{{Lang: i18n.Base, Words: english}}, nil
	}
	return []commandWords{{Lang: def.Tag, Words: own}, {Lang: i18n.Base, Words: english}}, nil
}

func wordsOf(texts *i18n.Catalogue, dirs Dirs) map[string]string {
	words := map[string]string{"events": dirs.Events, "places": dirs.Places}
	for name, key := range commandKeys {
		// A web directory from before the commands has no words for them.
		if word := texts.T(key); word != key {
			words[name] = word
		}
	}
	return words
}
