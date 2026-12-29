package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// wcsSource fetches events from a WordPress site running the "Weekly Class
// Schedule" plugin (by CurlyThemes) via its admin-ajax.php endpoint — the
// same request its own frontend Vue widget makes, found by inspecting the
// browser's network tab (there's no documented public API for this plugin).
//
// This is hand-written Go rather than a generic RSS/JSON mapping because the
// endpoint needs: PHP-array-style repeated query params for the taxonomy
// filter, a computed rolling date-range window, and a genuine data quirk in
// how it reports times (see parseWCSLocal) that a generic mapper shouldn't
// have to special-case.
type wcsSource struct {
	cfg        config.Source
	run        Run
	retryPause time.Duration
}

func newWCSSource(cfg config.Source, run Run) *wcsSource {
	return &wcsSource{cfg: cfg, run: run, retryPause: 2 * time.Second}
}

func (s *wcsSource) Name() string { return s.cfg.Name }

type wcsTerm struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type wcsEvent struct {
	Title     string `json:"title"`
	ID        int    `json:"id"`
	Timestamp int64  `json:"timestamp"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Excerpt   string `json:"excerpt"`
	Permalink string `json:"permalink"`
	Visible   bool   `json:"visible"`
	Terms     struct {
		WcsType []wcsTerm `json:"wcs_type"`
		WcsRoom []wcsTerm `json:"wcs_room"`
	} `json:"terms"`
}

// The endpoint answers ranges of at most wcsWindowDays+1 days (both ends
// included): a longer one gets "[]" with status 200, or status 500. A longer
// daysAhead is therefore requested in several windows.
const wcsWindowDays = 30

// maxWCSDaysAhead bounds the number of requests of one source.
const maxWCSDaysAhead = 3653 // ten years and one day

// The endpoint also answers some requests with status 500 at random, and the
// same request succeeds a moment later: a window is tried wcsAttempts times,
// with a growing pause.
const wcsAttempts = 4

func (s *wcsSource) Fetch(ctx context.Context) ([]model.Event, error) {
	daysAhead := s.cfg.DaysAhead
	if daysAhead <= 0 {
		daysAhead = 30
	}
	daysAhead = min(daysAhead, maxWCSDaysAhead)

	clk := s.run.Clock.Frozen()
	today, err := time.ParseInLocation("2006-01-02", clk.Today(), clk.Loc)
	if err != nil {
		return nil, fmt.Errorf("determine today: %w", err)
	}
	until := today.AddDate(0, 0, daysAhead)

	var events []model.Event
	seen := map[string]bool{}
	for start := today; !start.After(until); start = start.AddDate(0, 0, wcsWindowDays+1) {
		end := start.AddDate(0, 0, wcsWindowDays)
		if end.After(until) {
			end = until
		}
		window, err := s.fetchWindow(ctx, start, end, clk)
		if err != nil {
			return nil, err
		}
		for _, e := range window {
			if seen[e.Source.SourceID] {
				continue
			}
			seen[e.Source.SourceID] = true
			events = append(events, e)
		}
		if err := checkItemCount(len(events), s.run.MaxEvents); err != nil {
			return nil, err
		}
	}
	// Single windows may well be empty (holidays). Nothing in the whole
	// range is how the endpoint refuses a request, and must not count as a
	// success: the previous events are kept.
	if len(events) == 0 {
		return nil, fmt.Errorf("no events from %s to %s: the calendar is empty or the site refused the request",
			today.Format("2006-01-02"), until.Format("2006-01-02"))
	}
	return events, nil
}

// fetchWindow requests the events from start to end, both included.
func (s *wcsSource) fetchWindow(ctx context.Context, start, end time.Time, clk model.Clock) ([]model.Event, error) {
	q := url.Values{}
	q.Set("action", "wcs_get_events_json")
	q.Set("start", start.Format("2006-01-02"))
	q.Set("end", end.Format("2006-01-02"))
	for _, id := range s.cfg.WCSTypeIDs {
		q.Add("content[wcs_type][]", strconv.Itoa(id))
	}

	reqURL := strings.TrimSuffix(s.cfg.URL, "/") + "/wp-admin/admin-ajax.php?" + q.Encode()

	body, err := s.get(ctx, reqURL)
	if err != nil {
		return nil, err
	}
	return parseWCS(body, s.cfg, clk, s.run.MaxEvents)
}

// get returns the answer to reqURL, trying again after status 500.
func (s *wcsSource) get(ctx context.Context, reqURL string) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		body, status, err := s.getOnce(ctx, reqURL)
		if status != http.StatusInternalServerError || attempt == wcsAttempts {
			return body, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(time.Duration(attempt) * s.retryPause):
		}
	}
}

// getOnce sends one request; status is 0 if there was no response.
func (s *wcsSource) getOnce(ctx context.Context, reqURL string) (body []byte, status int, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("build request: %w", err)
	}
	resp, err := s.run.Client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("fetch %s: %w", reqURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("fetch %s: unexpected status %s", reqURL, resp.Status)
	}

	body, err = httpfetch.ReadBody(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response: %w", err)
	}
	return body, resp.StatusCode, nil
}

// parseWCS maps the plugin's answer, a JSON array of events (or null).
// The array is decoded one event at a time, so an answer with very many
// entries is counted (checkItemCount) before memory is spent on them, and
// entries without a usable start take up none.
//
//nolint:funlen // accepted: over the size or complexity limit, split when next changed
func parseWCS(body []byte, cfg config.Source, clk model.Clock, maxEvents int) ([]model.Event, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	if tok == nil {
		return nil, nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return nil, errors.New("parse response: expected an array of events")
	}

	var events []model.Event
	for n := 1; dec.More(); n++ {
		if err := checkItemCount(n, maxEvents); err != nil {
			return nil, err
		}
		var e wcsEvent
		if err := dec.Decode(&e); err != nil {
			return nil, fmt.Errorf("parse response: %w", err)
		}
		// visible == false: a canceled occurrence of a recurring class
		// (mirrors the source's own meta._wcs_canceled list). Kept and
		// flagged, see model.Event.Cancelled.
		cancelled := !e.Visible

		start, err := parseWCSLocal(e.Start, clk.Loc)
		if err != nil {
			continue
		}
		date, startTime := clk.LocalParts(start)
		endTime := ""
		if end, err := parseWCSLocal(e.End, clk.Loc); err == nil {
			var endDate string
			endDate, endTime = clk.LocalParts(end)
			endTime = model.EndClock(date, startTime, endDate, endTime)
		}

		category := ""
		if len(e.Terms.WcsType) > 0 {
			category = textclean.CleanText(e.Terms.WcsType[0].Name)
			if mapped, ok := cfg.CategoryMap[e.Terms.WcsType[0].Slug]; ok {
				category = mapped
			}
		}

		room := ""
		if len(e.Terms.WcsRoom) > 0 {
			room = textclean.CleanText(e.Terms.WcsRoom[0].Name)
		}
		location := wcsLocation(cfg.LocationDefault, room)

		events = append(events, model.Event{
			Title:       textclean.CleanText(e.Title),
			Description: textclean.CleanMultiline(e.Excerpt),
			Category:    category,
			Date:        date,
			StartTime:   startTime,
			EndTime:     endTime,
			Location:    location,
			// Unknown: the plugin's API exposes no price.
			Price:     model.Price{},
			Organizer: cfg.Organizer,
			URL:       wcsLink(cfg.URL, e.Permalink),
			// The plugin's API exposes no per-event signal for either of
			// these, so both are always false here - a known limitation,
			// not a claim that no wcs class ever requires booking. Revisit
			// if a real per-event field turns up in the API response.
			TicketRequired:       false,
			RegistrationRequired: false,
			// Per-source, not per-event (see config.Source.FamilyFriendly
			// doc comment) - true only if this source's config says so.
			FamilyFriendly: cfg.FamilyFriendly,
			Cancelled:      cancelled,
			Source: model.SourceRef{
				Name:     cfg.Name,
				SourceID: fmt.Sprintf("%d-%d", e.ID, e.Timestamp),
			},
			LastSeen: clk.Now().UTC(),
		})
	}
	return events, nil
}

// wcsLink is the event's link: permalink, resolved against the site's URL if
// it is relative (as the html source does for href), and kept only if
// textclean.SafeLinkOrMailto accepts it.
func wcsLink(siteURL, permalink string) string {
	permalink = strings.TrimSpace(permalink)
	if permalink == "" {
		return "" // resolving "" would link every such event to the site
	}
	base, err := url.Parse(strings.TrimSuffix(siteURL, "/") + "/")
	if err != nil {
		return ""
	}
	u, err := base.Parse(permalink)
	if err != nil {
		return ""
	}
	return textclean.SafeLinkOrMailto(u.String())
}

// wcsLocation builds the event location from locationDefault ("Venue,
// Street 1, 12345 City") and the optional wcs_room term. The venue (the part
// before the first comma) becomes the name, so lists, place matching and the
// map refer to the house rather than to one of its rooms; the room goes into
// the full address right after the venue:
// "Venue, Bewegungsraum, Street 1, 12345 City".
func wcsLocation(locationDefault, room string) model.Location {
	venue, rest, hasRest := strings.Cut(locationDefault, ",")
	venue = strings.TrimSpace(venue)
	parts := []string{venue}
	if room != "" {
		parts = append(parts, room)
	}
	if hasRest {
		if r := strings.TrimSpace(rest); r != "" {
			parts = append(parts, r)
		}
	}
	if len(parts) == 1 {
		return model.Location{Name: venue}
	}
	return model.Location{Name: venue, Address: strings.Join(parts, ", ")}
}

// parseWCSLocal parses the plugin's "start"/"end" strings. Despite the
// literal "+00:00"/"Z" suffix they carry, the digits are already the
// venue's local wall-clock time, not a real UTC instant — confirmed for the
// first wcs source this was built against (a Berlin venue whose published
// "16:30–18:00" matched the raw digits directly; a genuine UTC->local
// conversion would have shifted them by +2h in summer). So only the first
// 19 characters ("2006-01-02T15:04:05") are parsed, as instance-local time
// (loc), ignoring the (incorrect) offset suffix entirely. This
// assumes the venue is in the instance's timezone.
//
// This is a verified one-off for THIS plugin, not a general rule - do not
// copy this trick into a new source without individually re-verifying it
// against that source's real published times. Comparable aggregator
// projects (e.g. judell/community-calendar, see their docs/timezone.md)
// report feeds within a single city that genuinely use different timezones
// because the platform (Meetup, Eventbrite, ...) stamps its own default
// instead of the venue's - so "the digits are already local" is never a
// safe default assumption, only something to confirm per source. See
// https://docs.openlitfass.org/?page=source-types#weekly-class-schedule-wcs for the long version.
func parseWCSLocal(s string, loc *time.Location) (time.Time, error) {
	if len(s) < 19 {
		return time.Time{}, fmt.Errorf("timestamp too short: %q", s)
	}
	return time.ParseInLocation("2006-01-02T15:04:05", s[:19], loc)
}
