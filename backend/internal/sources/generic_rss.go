package sources

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/mapping"
	"openlitfass/backend/internal/model"
)

type rssSource struct {
	cfg config.Source
	run Run
}

func newRSSSource(cfg config.Source, run Run) *rssSource {
	return &rssSource{cfg: cfg, run: run}
}

func (s *rssSource) Name() string { return s.cfg.Name }

type rssFeed struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Fields []rssField `xml:",any"`
}

type rssField struct {
	XMLName xml.Name
	Value   string     `xml:",chardata"`
	Attrs   []xml.Attr `xml:",any,attr"`
}

// putRSSValue stores v under key; a repeated key becomes a list.
func putRSSValue(item map[string]interface{}, key, v string) {
	if existing, ok := item[key]; ok {
		switch e := existing.(type) {
		case []interface{}:
			item[key] = append(e, v)
		default:
			item[key] = []interface{}{e, v}
		}
		return
	}
	item[key] = v
}

func (s *rssSource) Fetch(ctx context.Context) ([]model.Event, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	resp, err := s.run.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", s.cfg.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: unexpected status %s", s.cfg.URL, resp.Status)
	}

	body, err := httpfetch.ReadBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return parseRSS(body, s.cfg, s.run.Clock.Frozen(), s.run.MaxEvents, s.run.Hours)
}

// parseRSS maps the items of an RSS feed through cfg.Mapping.
func parseRSS(body []byte, cfg config.Source, clk model.Clock, maxEvents int, book *HoursBook) ([]model.Event, error) {
	if err := checkMarkupSize(body, maxXMLTags); err != nil {
		return nil, err
	}
	var feed rssFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("parse rss: %w", err)
	}

	// Mapping is a pointer (see config.Source doc comment) so "wcs"
	// sources don't carry an empty mapping block; "rss"/"json" sources
	// always set it, but fall back to the zero value defensively rather
	// than panicking on a config mistake.
	m, err := compiledMapping(cfg)
	if err != nil {
		return nil, err
	}
	exp, err := newExpander(cfg, book, nil)
	if err != nil {
		return nil, err
	}

	if err := checkItemCount(len(feed.Channel.Items), maxEvents); err != nil {
		return nil, err
	}
	events := make([]model.Event, 0, len(feed.Channel.Items))
	for _, raw := range feed.Channel.Items {
		item := make(map[string]interface{}, len(raw.Fields))
		for _, f := range raw.Fields {
			key := strings.ToLower(f.XMLName.Local)
			putRSSValue(item, key, f.Value)
			// Attributes as "<tag>@<attr>", e.g. "enclosure@url" or
			// "content@url" (media:content): the namespace prefix is dropped
			// like for the element names.
			for _, a := range f.Attrs {
				putRSSValue(item, key+"@"+strings.ToLower(a.Name.Local), a.Value)
			}
		}
		ev := mapping.BuildEvent(item, &m, cfg.Name, clk)
		events = append(events, exp.expand(ev, m.LastDay(item, ev, clk), m.EventHours(item), clk)...)
		if err := checkItemCount(len(events), maxEvents); err != nil {
			return nil, err
		}
	}
	return events, nil
}
