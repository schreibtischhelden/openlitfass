package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

// InstanceSource ("type": "openlitfass") takes over the events another
// openLitfass instance publishes: url is that instance's site (e.g.
// "https://weissens.ee"), the source reads <url>/data/events.json and, for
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
type InstanceSource struct {
	cfg config.SourceConfig
}

func NewInstanceSource(cfg config.SourceConfig) *InstanceSource {
	return &InstanceSource{cfg: cfg}
}

func (s *InstanceSource) Name() string { return s.cfg.Name }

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
}

func (s *InstanceSource) Fetch(ctx context.Context) ([]model.Event, error) {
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
		var blocked *BlockedError
		if errors.As(err, &blocked) {
			return nil, err
		}
		log.Printf("source %q: %sdata/site.json: %v (using timezone %s)", s.cfg.Name, base, err, model.DefaultTimezone)
	} else if status == http.StatusOK {
		if err := json.Unmarshal(siteBody, &site); err != nil {
			log.Printf("source %q: %sdata/site.json: %v (using timezone %s)", s.cfg.Name, base, err, model.DefaultTimezone)
		}
	}
	if site.BaseURL == "" {
		site.BaseURL = base
	}
	return parseInstanceEvents(body, s.cfg, site)
}

func (s *InstanceSource) get(ctx context.Context, rawURL string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}
	body, err := readBody(resp.Body)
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

func parseInstanceEvents(body []byte, cfg config.SourceConfig, site remoteSite) ([]model.Event, error) {
	var in remoteEvents
	if err := json.Unmarshal(body, &in); err != nil {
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
		e.Source = model.SourceRef{Name: cfg.Name, SourceID: e.ID}
		e.ID = ""
		e.SourceName, e.Sources, e.Aliases = "", nil, nil
		e.Place, e.PlaceID = "", ""
		e.Categories = mainCategoryFirst(e.Category, e.Categories)
		convertTimezone(&e, from, model.Local)
		e.Imported = true
		out = append(out, e)
	}
	if skipped > 0 {
		log.Printf("source %q: skipped %d event(s) the other instance took over from elsewhere", cfg.Name, skipped)
	}
	return out, nil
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
