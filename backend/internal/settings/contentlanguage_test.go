package settings

import (
	"slices"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
)

func TestResolveContentLanguagePrecedence(t *testing.T) {
	german, french := "de", "fr"
	for _, tt := range []struct {
		name       string
		flag       *string
		env        string
		file       string
		want, from string
	}{
		{"flag wins", &french, "it", german, "fr", "-content-language"},
		{"environment overrides instance.json", nil, " it ", german, "it", EnvContentLanguage},
		{"instance.json", nil, "", "de-AT", "de-AT", "instance.json contentLanguage"},
		{"the interface language by default", nil, "", "", "en", "language"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			t.Setenv(EnvContentLanguage, tt.env)

			// Act
			s, err := Resolve(instance.Config{Language: "en", Languages: []string{"de"}, ContentLanguage: tt.file}, Flags{ContentLanguage: tt.flag})

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if s.ContentLanguage != (Setting[string]{Value: tt.want, Source: tt.from}) {
				t.Errorf("got %+v", s.ContentLanguage)
			}
			if s.SiteOptions().ContentLanguage != tt.want || s.Fetch().ContentLanguage != tt.want {
				t.Error("not passed on to the site and the fetch run")
			}
			if got := s.Fetch().Languages; !slices.Equal(got, []string{"en", "de"}) {
				t.Errorf("fetched languages = %q", got)
			}
		})
	}
}

func TestResolveContentLanguageRefusesWhatIsNoTag(t *testing.T) {
	_, err := Resolve(instance.Config{ContentLanguage: "German language"}, Flags{})

	if err == nil || !strings.Contains(err.Error(), `instance.json contentLanguage: invalid value "German language"`) {
		t.Errorf("err = %v", err)
	}
}
