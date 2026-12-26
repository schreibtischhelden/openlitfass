package site

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"testing"
)

// commandsIn reads the words for the commands from a page.
func commandsIn(t *testing.T, out, file string) []commandWords {
	t.Helper()
	body := readFile(t, filepath.Join(out, filepath.FromSlash(file)))
	m := regexp.MustCompile(`<script type="application/json" id="commands">(.*?)</script>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("%s has no words for the commands", file)
	}
	var commands []commandWords
	if err := json.Unmarshal([]byte(m[1]), &commands); err != nil {
		t.Fatal(err)
	}
	return commands
}

func TestBuildHasTheCommandsInTheLanguageOfTheInstanceAndInEnglish(t *testing.T) {
	out := buildLanguages(t, "de", "en")

	for _, file := range []string{"events/index.html", "en/events/index.html"} {
		got := commandsIn(t, out, file)
		if len(got) != 2 || got[0].Lang != "de" || got[1].Lang != "en" {
			t.Fatalf("%s: got %+v, want German, then English", file, got)
		}
		if own, english := got[0].Words, got[1].Words; own["events"] != "termine" || english["events"] != "events" ||
			own["saved"] != "gemerkt" || english["saved"] != "saved" {
			t.Errorf("%s: got %v and %v", file, own, english)
		}
	}
}

func TestBuildHasTheEnglishCommandsOnce(t *testing.T) {
	for _, language := range []string{"en", "en-GB", "xx"} {
		if got := commandsIn(t, buildLanguages(t, language), "events/index.html"); len(got) != 1 || got[0].Lang != "en" {
			t.Errorf("%s: got %+v, want the English words only", language, got)
		}
	}
	if got := commandsIn(t, buildLanguages(t, "en", "de"), "events/index.html"); len(got) != 1 {
		t.Errorf("a German page of an English site: got %+v, want the English words only", got)
	}
}
