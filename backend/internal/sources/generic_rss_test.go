package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/mapping"
)

func TestRSSAttributesForImages(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0"?>
<rss version="2.0" xmlns:media="http://search.yahoo.com/mrss/"><channel>
<item><title>Mit Bild</title><pubDate>Tue, 01 Dec 2026 19:00:00 +0100</pubDate>
<enclosure url="https://example.org/e.jpg" type="image/jpeg" length="1"/>
<media:content url="https://example.org/m.jpg" medium="image"/></item>
</channel></rss>`))
	}))
	defer srv.Close()

	m := &mapping.SourceMapping{
		Title: mapping.FieldRule{Path: "title"},
		Start: mapping.FieldRule{Path: "pubdate", Format: "RFC1123Z"},
		Image: mapping.FieldRule{Path: "enclosure@url"},
	}
	evs, err := newRSSSource(config.SourceConfig{Name: "rss", URL: srv.URL, Mapping: m}, runAt(liveClock)).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || evs[0].Image != "https://example.org/e.jpg" {
		t.Fatalf("enclosure@url: got %+v", evs)
	}

	m.Image = mapping.FieldRule{Path: "content@url"}
	evs, _ = newRSSSource(config.SourceConfig{Name: "rss", URL: srv.URL, Mapping: m}, runAt(liveClock)).Fetch(context.Background())
	if len(evs) != 1 || evs[0].Image != "https://example.org/m.jpg" {
		t.Fatalf("content@url (media:content): got %+v", evs)
	}
	if evs[0].Title != "Mit Bild" {
		t.Errorf("element text still mapped, got title %q", evs[0].Title)
	}
}

func TestInvalidMappingRegexFailsSource(t *testing.T) {
	t.Parallel()
	const feed = `<rss><channel><item><title>Konzert</title><description>5 €</description></item></channel></rss>`
	tests := map[string]struct {
		m    mapping.SourceMapping
		want string
	}{
		"field rule":  {mapping.SourceMapping{Title: mapping.FieldRule{Path: "title", Regex: "("}}, "mapping title: regex"},
		"price rule":  {mapping.SourceMapping{Price: mapping.PriceRule{AmountPath: "description", AmountRegex: "("}}, "mapping price: amountRegex"},
		"advance":     {mapping.SourceMapping{Price: mapping.PriceRule{AdvancePath: "description", AdvanceRegex: "[a"}}, "mapping price: advanceRegex"},
		"door":        {mapping.SourceMapping{Price: mapping.PriceRule{DoorPath: "description", DoorRegex: "*"}}, "mapping price: doorRegex"},
		"date format": {mapping.SourceMapping{StartTime: mapping.FieldRule{Path: "title", Regex: `\p{Nope}`}}, "mapping startTime: regex"},
	}
	for name, tt := range tests {
		m := tt.m
		_, err := parseRSS([]byte(feed), config.SourceConfig{Name: "t", Mapping: &m}, liveClock, 0)
		if err == nil {
			t.Fatalf("%s: invalid regex did not fail the source", name)
		}
		for _, want := range []string{`source "t"`, tt.want, "error parsing regexp"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q lacks %q", name, err, want)
			}
		}
	}
}

func TestValidMappingRegexWithoutMatchKeepsDefault(t *testing.T) {
	t.Parallel()
	const feed = `<rss><channel><item><title>Konzert</title></item></channel></rss>`
	m := mapping.SourceMapping{Category: mapping.FieldRule{Path: "title", Regex: `\d+`, Default: "Sonstiges"}}
	got, err := parseRSS([]byte(feed), config.SourceConfig{Name: "t", Mapping: &m}, liveClock, 0)
	if err != nil || len(got) != 1 || got[0].Category != "Sonstiges" {
		t.Errorf("got %+v, %v; want category Sonstiges", got, err)
	}
}
