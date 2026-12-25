package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// instanceSource ("type": "openlitfass") takes over the events another
// openLitfass instance publishes: url is that instance's site (e.g.
// "https://termine.musterstadt.example"), the source reads <url>/data/events.json and, for
// the timezone and the link back, <url>/data/site.json.
//
// Only one hop: events the other instance itself took over from a third
// one ("imported": true) are skipped, so an event never travels on from
// instance to instance and doesn't outlive its removal at the origin by
// being passed back.
//
// The events keep what the other instance published (title, description,
// categories, attributes, price, location, link) except what only makes
// sense there: its place references (placeId/place, see the source's own
// "place" field instead), its source names and its ids. A missing link
// points to the event on the other instance. Times are converted when the
// other instance runs in a different timezone.
type instanceSource struct {
	cfg config.Source
	run Run
}

func newInstanceSource(cfg config.Source, run Run) *instanceSource {
	return &instanceSource{cfg: cfg, run: run}
}

func (s *instanceSource) Name() string { return s.cfg.Name }

// EventsFormat is the newest data/events.json format this version reads
// (see writer.Format); a newer one is refused rather than misread.
const EventsFormat = 1

// remoteEvents is the part of another instance's data/events.json the
// source reads. Format 0 means a file written before "format" existed,
// which is format 1.
type remoteEvents struct {
	Format int           `json:"format"`
	Events []model.Event `json:"events"`
}

// remoteSite is the part of another instance's data/site.json the source
// reads.
type remoteSite struct {
	BaseURL  string `json:"baseUrl"`
	Timezone string `json:"timezone"`
	// ContentLanguage, else Language, is the language of the events that name
	// none.
	Language        string `json:"language"`
	ContentLanguage string `json:"contentLanguage"`
	// placeGeo maps the other instance's place ids to their coordinates,
	// from its data/places.json (see fetchPlaceGeo).
	placeGeo map[string][2]float64
}

// remotePlaces is the part of another instance's data/places.json that
// is read: the coordinates of each place.
type remotePlaces struct {
	Places []struct {
		ID  string  `json:"id"`
		Lat float64 `json:"lat"`
		Lon float64 `json:"lon"`
	} `json:"places"`
}

func (s *instanceSource) Fetch(ctx context.Context) ([]model.Event, error) {
	base, err := instanceBase(s.cfg.URL)
	if err != nil {
		return nil, err
	}
	body, status, err := s.get(ctx, base+"data/events.json")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("fetch %sdata/events.json: unexpected status %d", base, status)
	}
	// site.json only adds the timezone and the link target; without it
	// (an older or customised site) the defaults apply.
	site := remoteSite{}
	if siteBody, status, err := s.get(ctx, base+"data/site.json"); err != nil {
		var blocked *httpfetch.BlockedError
		if errors.As(err, &blocked) {
			return nil, err
		}
		s.run.logger().Warn("site.json of the other instance not usable, using the default timezone", slog.String("source", s.cfg.Name), logging.Text("url", base+"data/site.json"), slog.String("timezone", model.DefaultTimezone), logging.Err(err))
	} else if status == http.StatusOK {
		if err := unmarshalRemote(siteBody, &site); err != nil {
			s.run.logger().Warn("site.json of the other instance not usable, using the default timezone", slog.String("source", s.cfg.Name), logging.Text("url", base+"data/site.json"), slog.String("timezone", model.DefaultTimezone), logging.Err(err))
		}
	}
	if site.BaseURL == "" {
		site.BaseURL = base
	}
	site.placeGeo = s.fetchPlaceGeo(ctx, base)
	return parseInstanceEvents(body, s.cfg, site, s.run)
}

// fetchPlaceGeo reads the coordinates of the other instance's places, so
// that its events can carry them (for "area" and the map). Optional like
// site.json: on any failure the events just have fewer coordinates.
func (s *instanceSource) fetchPlaceGeo(ctx context.Context, base string) map[string][2]float64 {
	body, status, err := s.get(ctx, base+"data/places.json")
	if err != nil {
		s.run.logger().Warn("places.json of the other instance not usable, events keep only their own coordinates", slog.String("source", s.cfg.Name), logging.Text("url", base+"data/places.json"), logging.Err(err))
		return nil
	}
	if status != http.StatusOK {
		return nil
	}
	return parsePlaceGeo(body, s.cfg.Name, s.run.logger())
}

func parsePlaceGeo(body []byte, name string, l *slog.Logger) map[string][2]float64 {
	var in remotePlaces
	if err := unmarshalRemote(body, &in); err != nil {
		logging.OrDiscard(l).Warn("places.json of the other instance not usable, events keep only their own coordinates", slog.String("source", name), logging.Err(err))
		return nil
	}
	geo := map[string][2]float64{}
	for _, p := range in.Places {
		if p.ID == "" || (p.Lat == 0 && p.Lon == 0) || p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180 {
			continue
		}
		geo[p.ID] = [2]float64{p.Lat, p.Lon}
	}
	return geo
}

// unmarshalRemote decodes a file of the other instance, within
// maxJSONElements values.
func unmarshalRemote(body []byte, v any) error {
	if err := checkJSONSize(body); err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

func (s *instanceSource) get(ctx context.Context, rawURL string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.run.Client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}
	body, err := httpfetch.ReadBody(resp.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("read %s: %w", rawURL, err)
	}
	return body, resp.StatusCode, nil
}

// instanceBase normalises the configured url to the site's base with a
// trailing slash. A url pointing at data/events.json itself is accepted.
func instanceBase(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("url %q is not the http(s) address of an openLitfass site", raw)
	}
	u.RawQuery, u.Fragment = "", ""
	u.Path = strings.TrimSuffix(u.Path, "data/events.json")
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u.String(), nil
}

// parseInstanceEvents maps the other instance's events.json; their times move
// from the zone of its site.json to the instance timezone of run, whose
// MaxEvents bounds the number of items.
func parseInstanceEvents(body []byte, cfg config.Source, site remoteSite, run Run) ([]model.Event, error) {
	var in remoteEvents
	if err := unmarshalRemote(body, &in); err != nil {
		return nil, fmt.Errorf("%s is not an openLitfass events.json: %w", cfg.URL, err)
	}
	if in.Format > EventsFormat {
		return nil, fmt.Errorf("events.json format %d is newer than this openLitfass version reads (%d), update openLitfass", in.Format, EventsFormat)
	}
	tz := site.Timezone
	if tz == "" {
		tz = model.DefaultTimezone
	}
	from, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("site.json timezone %q: %w", tz, err)
	}
	if err := checkItemCount(len(in.Events), run.MaxEvents); err != nil {
		return nil, err
	}
	link := strings.TrimRight(site.BaseURL, "/") + "/#"

	out := make([]model.Event, 0, len(in.Events))
	skipped := 0
	for _, e := range in.Events {
		if e.Imported {
			skipped++
			continue
		}
		if e.URL == "" && e.ID != "" {
			e.URL = link + url.PathEscape(e.ID)
		}
		if e.Location.Lat == nil || e.Location.Lng == nil {
			e.Location.Lat, e.Location.Lng = nil, nil
			if g, ok := site.placeGeo[e.PlaceID]; ok {
				lat, lng := g[0], g[1]
				e.Location.Lat, e.Location.Lng = &lat, &lng
			}
		}
		e.Source = model.SourceRef{Name: cfg.Name, SourceID: e.ID}
		e.ID = ""
		e.SourceName, e.Sources, e.Aliases = "", nil, nil
		e.Place, e.PlaceID = "", ""
		e.Categories = mainCategoryFirst(e.Category, e.Categories)
		e.Price = e.Price.Normalize()
		convertTimezone(&e, from, run.Clock.Loc)
		e.Language, e.DescriptionLanguage = firstTag(e.Language, cfg.Language, site.ContentLanguage, site.Language), firstTag(e.DescriptionLanguage)
		e.Imported = true
		out = append(out, e)
	}
	if skipped > 0 {
		run.logger().Info("skipped events the other instance took over from elsewhere", slog.String("source", cfg.Name), slog.Int("count", skipped))
	}
	return out, nil
}

// firstTag is the first of tags that is a language tag, "" without one.
func firstTag(tags ...string) string {
	for _, tag := range tags {
		if tag, err := langtag.Parse(tag); err == nil {
			return tag
		}
	}
	return ""
}

// mainCategoryFirst puts main in front of all, so withCommonFilters
// (which takes the first category without a categoryMap entry as the main
// one) keeps the main category the other instance chose.
func mainCategoryFirst(main string, all []string) []string {
	if main == "" || len(all) == 0 {
		return all
	}
	out := make([]string, 0, len(all)+1)
	out = append(out, main)
	for _, c := range all {
		if !strings.EqualFold(strings.TrimSpace(c), strings.TrimSpace(main)) {
			out = append(out, c)
		}
	}
	return out
}

// convertTimezone moves the wall-clock date and times of e from one zone
// to another. All-day events (no start time) keep their date.
func convertTimezone(e *model.Event, from, to *time.Location) {
	if from.String() == to.String() || e.StartTime == "" {
		return
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", e.Date+" "+e.StartTime, from)
	if err != nil {
		return
	}
	if e.EndTime != "" {
		if end, err := time.ParseInLocation("2006-01-02 15:04", e.Date+" "+e.EndTime, from); err == nil {
			e.EndTime = end.In(to).Format("15:04")
		}
	}
	e.Date, e.StartTime = start.In(to).Format("2006-01-02"), start.In(to).Format("15:04")
}
