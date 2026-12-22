package httpfetch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// tdmrepMaxBytes bounds the tdmrep.json that is read.
const tdmrepMaxBytes = 512 << 10

// tdmrepCache keeps one parsed /.well-known/tdmrep.json per origin, like
// robotsCache. A missing, unreachable or invalid file means the origin
// makes no TDMRep statement: nothing is reserved.
type tdmrepCache struct {
	now func() time.Time

	mu      sync.Mutex
	origins map[string]tdmrepEntry
}

type tdmrepEntry struct {
	rules   []tdmrepRule
	expires time.Time
}

type tdmrepRule struct {
	location *regexp.Regexp
	value    tdmValue
}

func newTDMRepCache() *tdmrepCache {
	return &tdmrepCache{now: time.Now, origins: map[string]tdmrepEntry{}}
}

// reservation returns the tdm-reservation tdmrep.json gives u: the first
// rule whose location matches (TDMRep section 6.1), else unset. client
// fetches a tdmrep.json that is not cached.
func (c *tdmrepCache) reservation(ctx context.Context, client *http.Client, u *url.URL) (tdmValue, error) {
	if u.Scheme != "http" && u.Scheme != "https" {
		return tdmUnset, nil
	}
	origin := u.Scheme + "://" + u.Host
	now := c.now()
	c.mu.Lock()
	entry, ok := c.origins[origin]
	c.mu.Unlock()
	if !ok || !now.Before(entry.expires) {
		var err error
		if entry, err = c.fetch(ctx, client, origin); err != nil {
			return tdmUnset, err
		}
		c.mu.Lock()
		c.origins[origin] = entry
		c.mu.Unlock()
	}
	path := u.Path
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	for _, r := range entry.rules {
		if r.location.MatchString(path) {
			return r.value, nil
		}
	}
	return tdmUnset, nil
}

// fetch loads origin/.well-known/tdmrep.json. An error is returned only
// when the source's own context ended or the address is not public
// (dialguard.go); that is not cached.
func (c *tdmrepCache) fetch(ctx context.Context, client *http.Client, origin string) (tdmrepEntry, error) {
	now := c.now()
	none := func(ttl time.Duration) (tdmrepEntry, error) {
		return tdmrepEntry{expires: now.Add(ttl)}, nil
	}

	rctx, cancel := context.WithTimeout(ctx, robotsFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, origin+"/.well-known/tdmrep.json", nil) //nolint:gosec // origin is the host of a configured source URL, the request the source is about to make anyway
	if err != nil {
		return tdmrepEntry{}, fmt.Errorf("tdmrep.json for %s: %w", origin, err)
	}
	req.Header.Set("Accept", "application/json, */*;q=0.5")
	resp, err := client.Do(req) //nolint:gosec // see NewRequestWithContext above
	if err != nil {
		if ctx.Err() != nil {
			return tdmrepEntry{}, fmt.Errorf("tdmrep.json for %s: %w", origin, ctx.Err())
		}
		if p := privateAddressError(err); p != nil {
			return tdmrepEntry{}, fmt.Errorf("%s: %w", origin, p)
		}
		return none(robotsErrorTTL)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 500:
		return none(robotsErrorTTL)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return none(robotsTTL)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, tdmrepMaxBytes))
	if err != nil {
		if ctx.Err() != nil {
			return tdmrepEntry{}, fmt.Errorf("tdmrep.json for %s: %w", origin, ctx.Err())
		}
		return none(robotsErrorTTL)
	}
	return tdmrepEntry{rules: parseTDMRep(body), expires: now.Add(robotsTTL)}, nil
}

// parseTDMRep reads the rules of a tdmrep.json. Invalid JSON gives no
// rules; a rule without a usable location is skipped, one with an invalid
// tdm-reservation is kept as unset so it still shadows later rules.
func parseTDMRep(body []byte) []tdmrepRule {
	var raw []struct {
		Location    string          `json:"location"`
		Reservation json.RawMessage `json:"tdm-reservation"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil
	}
	rules := make([]tdmrepRule, 0, len(raw))
	for _, r := range raw {
		re := locationPattern(r.Location)
		if re == nil {
			continue
		}
		v := strings.TrimSpace(string(r.Reservation))
		switch v { // the spec calls the value a boolean but writes 1 and 0
		case "true":
			v = "1"
		case "false":
			v = "0"
		}
		rules = append(rules, tdmrepRule{location: re, value: parseTDMValue(v)})
	}
	return rules
}

// locationPattern compiles a TDMRep location: a path prefix in which "*"
// matches any characters and a final "$" anchors the end, as in
// robots.txt. A location that cannot be compiled gives nil, like an
// unusable one.
func locationPattern(loc string) *regexp.Regexp {
	if !strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "*") {
		return nil
	}
	anchored := strings.HasSuffix(loc, "$")
	loc = strings.TrimSuffix(loc, "$")
	if u, err := url.PathUnescape(loc); err == nil {
		loc = u
	}
	parts := strings.Split(loc, "*")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	expr := "^" + strings.Join(parts, ".*")
	if anchored {
		expr += "$"
	}
	re, err := regexp.Compile(expr)
	if err != nil { // e.g. %ff unescapes to invalid UTF-8
		return nil
	}
	return re
}
