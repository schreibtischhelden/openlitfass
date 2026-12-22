package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

// SampleOptions configures RunSample.
type SampleOptions struct {
	// Timezone is the instance's IANA zone (instance.json "timezone").
	// Empty keeps model.Local.
	Timezone string
	// Now is the time the run takes as now: for the mapping (dates without
	// a year, LastSeen) and for "today" in the common filters. Zero means
	// time.Now().
	Now time.Time
	// Presets replaces the presets shipped with the core when the source
	// file sets "preset" (see config.ParseSource); nil uses the shipped
	// ones.
	Presets []config.Preset
}

// SampleResult is what RunSample makes of a sample.
type SampleResult struct {
	// Config is the source config after preset expansion.
	Config config.SourceConfig
	// Events are the events as the source's mapping builds them, before
	// the common filters.
	Events []model.Event
	// Kept are the events the common filters keep: what a run would
	// publish for this source.
	Kept []model.Event
	// Dropped are the events the common filters drop, with the reason.
	Dropped []DroppedEvent
}

// DroppedEvent is an event the common filters dropped.
type DroppedEvent struct {
	Event model.Event
	// Reason is one of the Drop* constants.
	Reason string
}

// sampleURL stands in for a json source without "url"; the request never
// leaves the process.
const sampleURL = "https://sample.invalid/"

// RunSample runs one source against a sample of its response, without
// network access: source is a source file as the loader reads it
// (<instance>/sources/*.json, "preset" included), sample is the body its
// URL would return. It supports the types "html", "json", "rss" and
// "ical", parses the sample as Fetch of that type does and applies the
// common filters (withCommonFilters).
//
// Differences from a real run:
//   - No request is made: no robots.txt or opt-out checks, no "steps" or
//     "forEach" requests, and a json source reads only the sample, without
//     following "nextPath".
//   - An ical source is expanded from 2000 to 2100 instead of the
//     "daysAhead" window starting today; the common filters still apply
//     "daysAhead" and drop past events.
//
// A config error (invalid JSON, unknown preset, unsupported type) and an
// error of the parser are returned as error.
//
// RunSample sets model.Local to opts.Timezone for its duration, so it must
// not run concurrently with other code of this package that uses
// model.Local.
func RunSample(source, sample []byte, opts SampleOptions) (SampleResult, error) {
	cfg, err := config.ParseSource(source, opts.Presets)
	if err != nil {
		return SampleResult{}, err
	}
	res := SampleResult{Config: cfg}

	prevLocal := model.Local
	defer func() { model.Local = prevLocal }()
	if err := model.SetTimezone(opts.Timezone); err != nil {
		return res, fmt.Errorf("timezone %q: %w", opts.Timezone, err)
	}

	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}

	events, err := parseSample(cfg, sample, now)
	if err != nil {
		return res, err
	}
	res.Events = events
	kept, err := filterEvents(events, cfg, now, func(e model.Event, reason string) {
		res.Dropped = append(res.Dropped, DroppedEvent{Event: e, Reason: reason})
	})
	if err != nil {
		return res, err
	}
	res.Kept = kept
	return res, nil
}

// parseSample turns sample into events as Fetch of cfg.Type would turn
// the response.
func parseSample(cfg config.SourceConfig, sample []byte, now time.Time) ([]model.Event, error) {
	switch cfg.Type {
	case "html":
		return parseHTMLEvents(string(sample), cfg, now.UTC())
	case "rss":
		return parseRSS(sample, cfg, now.UTC())
	case "json":
		cfg.NextPath = ""
		if cfg.URL == "" {
			cfg.URL = sampleURL
		}
		// The page parsing of a json source lives in fetchPage, together
		// with its request, so the sample is served through a client.
		client := &http.Client{Transport: sampleResponder(sample)}
		return NewJSONSource(cfg).fetch(context.Background(), client, now.UTC())
	case "ical":
		body := string(sample)
		if !strings.Contains(body, "BEGIN:VCALENDAR") {
			return nil, errors.New("sample is not an iCalendar file")
		}
		from := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		to := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
		return parseICal(body, cfg, from, to, now.UTC())
	}
	return nil, fmt.Errorf("type %q is not supported by RunSample (html, json, rss, ical)", cfg.Type)
}

// sampleResponder answers every request with 200 and the sample.
type sampleResponder []byte

func (s sampleResponder) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		_ = req.Body.Close()
	}
	return &http.Response{
		StatusCode:    http.StatusOK,
		Status:        "200 OK",
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{},
		Body:          io.NopCloser(strings.NewReader(string(s))),
		ContentLength: int64(len(s)),
		Request:       req,
	}, nil
}
