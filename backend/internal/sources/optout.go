package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"openlitfass/backend/internal/model"
)

// Publisher opt-out signals besides robots.txt (BlockRobots). Each one is a
// BlockedError.Reason.
const (
	// BlockTDM: the publisher reserves text and data mining rights (W3C
	// TDMRep: /.well-known/tdmrep.json, the tdm-reservation header or
	// <meta name="tdm-reservation">).
	BlockTDM = "tdm"
	// BlockNoindex: X-Robots-Tag or <meta name="robots"> says noindex,
	// none or noarchive. Generic directives count only on HTML pages a
	// source scrapes (asHTMLPage): feeds and APIs often carry a CMS
	// default "noindex" that only keeps the endpoint itself out of search
	// results. Directives addressed to openLitfass count everywhere.
	BlockNoindex = "noindex"
	// BlockAuth: the server answered 401 or 403 to a source without
	// credentials ("authEnv", auth.go). openLitfass never works around an
	// access restriction, and there is no override.
	BlockAuth = "auth"
)

const (
	// tdmrepMaxBytes bounds the tdmrep.json that is read.
	tdmrepMaxBytes = 512 << 10
	// headMaxBytes bounds how much of an HTML page is scanned for
	// <meta> opt-outs; they belong in <head>.
	headMaxBytes = 1 << 20
)

type ignoreTdmKey struct{}

type ignoreNoindexKey struct{}

type htmlPageKey struct{}

// asHTMLPage marks requests for an HTML page a source scrapes, the only
// ones generic noindex/noarchive directives apply to.
func asHTMLPage(ctx context.Context) context.Context {
	return context.WithValue(ctx, htmlPageKey{}, true)
}

func isHTMLPage(ctx context.Context) bool {
	v, _ := ctx.Value(htmlPageKey{}).(bool)
	return v
}

func tdmIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreTdmKey{}).(bool)
	return v
}

func noindexIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreNoindexKey{}).(bool)
	return v
}

// withIgnoreTdm runs inner without the TDM reservation check (source config
// "ignoreTdm").
func withIgnoreTdm(inner Source) Source {
	return &contextSource{inner: inner, key: ignoreTdmKey{}}
}

// withIgnoreNoindex runs inner without the noindex/noarchive check (source
// config "ignoreNoindex").
func withIgnoreNoindex(inner Source) Source {
	return &contextSource{inner: inner, key: ignoreNoindexKey{}}
}

// contextSource runs inner with key set to true in its context.
type contextSource struct {
	inner Source
	key   any
}

func (s *contextSource) Name() string { return s.inner.Name() }

func (s *contextSource) Fetch(ctx context.Context) ([]model.Event, error) {
	return s.inner.Fetch(context.WithValue(ctx, s.key, true))
}

// tdmValue is a tdm-reservation as TDMRep defines it: unset, 0 or 1.
type tdmValue int8

const (
	tdmUnset tdmValue = iota
	tdmNotReserved
	tdmReserved
)

func parseTDMValue(s string) tdmValue {
	switch strings.TrimSpace(s) {
	case "1":
		return tdmReserved
	case "0":
		return tdmNotReserved
	}
	return tdmUnset // anything else is a protocol error: unset
}

// checkResponse applies the opt-outs a response carries. It returns a
// *BlockedError (and closes the body) or the response, whose body may have
// been partly read and is then restored. fileTDM is the tdmrep.json value
// for the request; the header overrides it and HTML <meta> overrides both
// (TDMRep section 6.7).
func checkResponse(resp *http.Response, fileTDM tdmValue) (*http.Response, error) {
	ctx := resp.Request.Context()
	u := resp.Request.URL.String()
	block := func(reason, detail string) (*http.Response, error) {
		_ = resp.Body.Close()
		return nil, &BlockedError{Reason: reason, URL: u, Detail: detail}
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		if c := credentialsFrom(ctx); c != nil {
			_ = resp.Body.Close()
			return nil, c.rejected(resp.Request.URL, resp.Status)
		}
		return block(BlockAuth, fmt.Sprintf("server answered %s; openLitfass does not fetch restricted content", resp.Status))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, nil
	}

	checkTDM, checkNoindex := !tdmIgnored(ctx), !noindexIgnored(ctx)
	tdm, tdmFrom := fileTDM, "/.well-known/tdmrep.json"
	if v := parseTDMValue(resp.Header.Get("Tdm-Reservation")); v != tdmUnset {
		tdm, tdmFrom = v, "tdm-reservation header"
	}
	page := isHTMLPage(ctx)
	noindex, noindexFrom := "", ""
	if d := robotsTagOptOut(resp.Header.Values("X-Robots-Tag"), page); d != "" {
		noindex, noindexFrom = d, "X-Robots-Tag header"
	}

	if (checkTDM || checkNoindex) && isHTML(resp.Header.Get("Content-Type")) {
		meta := scanHead(resp)
		if meta.tdm != tdmUnset {
			tdm, tdmFrom = meta.tdm, `<meta name="tdm-reservation">`
		}
		switch {
		case noindex != "":
		case meta.noindexOwn != "":
			noindex, noindexFrom = meta.noindexOwn, `<meta name="openlitfass">`
		case page && meta.noindex != "":
			noindex, noindexFrom = meta.noindex, `<meta name="robots">`
		}
	}

	if checkTDM && tdm == tdmReserved {
		return block(BlockTDM, "text and data mining rights reserved ("+tdmFrom+")")
	}
	if checkNoindex && noindex != "" {
		return block(BlockNoindex, noindex+" ("+noindexFrom+")")
	}
	return resp, nil
}

// forgetCached removes the HTTP cache entry of a request whose response an
// opt-out blocked: the cache (below politeTransport) stored it before the
// response checks ran, and a blocked page is not kept.
func forgetCached(req *http.Request) {
	if c := currentHTTPCache.Load(); c != nil && cacheable(req) {
		c.remove(cacheKey(req))
	}
}

func isHTML(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && (mt == "text/html" || mt == "application/xhtml+xml")
}

// robotsTagOptOut returns the first noindex, none or noarchive directive in
// X-Robots-Tag values that applies to openLitfass: prefixed with our
// product token ("openlitfass: noindex"), or unprefixed when generic is
// set. Directives for other crawlers ("googlebot: noindex") are skipped.
func robotsTagOptOut(values []string, generic bool) string {
	for _, v := range values {
		agent := ""
		for _, tok := range strings.Split(v, ",") {
			tok = strings.TrimSpace(tok)
			if name, rest, ok := strings.Cut(tok, ":"); ok {
				name = strings.ToLower(strings.TrimSpace(name))
				if !robotsParamDirectives[name] {
					agent, tok = name, strings.TrimSpace(rest)
				}
			}
			if (agent == "" && !generic) || (agent != "" && !strings.EqualFold(agent, productToken)) {
				continue
			}
			if d := optOutDirective(tok); d != "" {
				return d
			}
		}
	}
	return ""
}

// robotsParamDirectives are directives written "name: value"; any other
// "name:" prefix names a crawler.
var robotsParamDirectives = map[string]bool{
	"unavailable_after": true, "max-snippet": true, "max-image-preview": true, "max-video-preview": true,
}

func optOutDirective(tok string) string {
	switch d := strings.ToLower(strings.TrimSpace(tok)); d {
	case "noindex", "none", "noarchive":
		return d
	}
	return ""
}

func firstOptOut(content string) string {
	for _, tok := range strings.Split(content, ",") {
		if d := optOutDirective(tok); d != "" {
			return d
		}
	}
	return ""
}

type headMeta struct {
	tdm        tdmValue
	noindex    string // <meta name="robots">
	noindexOwn string // <meta name="openlitfass">
}

// scanHead reads the start of an HTML body up to <body> or </head> (at
// most headMaxBytes) for <meta name="tdm-reservation"> and <meta
// name="robots"> (or name="openlitfass"). The bytes read are put back in
// front of resp.Body, so the source still gets the whole page.
func scanHead(resp *http.Response) headMeta {
	var buf bytes.Buffer
	z := html.NewTokenizer(io.TeeReader(io.LimitReader(resp.Body, headMaxBytes), &buf))
	var m headMeta
scan:
	for {
		switch z.Next() {
		case html.ErrorToken:
			break scan
		case html.EndTagToken:
			if name, _ := z.TagName(); atom.Lookup(name) == atom.Head {
				break scan
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			a := atom.Lookup(name)
			if a == atom.Body {
				break scan
			}
			if a != atom.Meta || !hasAttr {
				continue
			}
			var metaName, content string
			for {
				k, v, more := z.TagAttr()
				switch string(k) {
				case "name":
					metaName = strings.ToLower(strings.TrimSpace(string(v)))
				case "content":
					content = string(v)
				}
				if !more {
					break
				}
			}
			switch metaName {
			case "tdm-reservation":
				if v := parseTDMValue(content); v != tdmUnset {
					m.tdm = v
				}
			case "robots":
				if m.noindex == "" {
					m.noindex = firstOptOut(content)
				}
			case strings.ToLower(productToken):
				if m.noindexOwn == "" {
					m.noindexOwn = firstOptOut(content)
				}
			}
		}
	}
	resp.Body = replayBody{Reader: io.MultiReader(&buf, resp.Body), Closer: resp.Body}
	return m
}

type replayBody struct {
	io.Reader
	io.Closer
}

// tdmrepCache keeps one parsed /.well-known/tdmrep.json per origin, like
// robotsCache. A missing, unreachable or invalid file means the origin
// makes no TDMRep statement: nothing is reserved.
type tdmrepCache struct {
	client *http.Client
	now    func() time.Time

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

func newTDMRepCache(client *http.Client) *tdmrepCache {
	return &tdmrepCache{client: client, now: time.Now, origins: map[string]tdmrepEntry{}}
}

// reservation returns the tdm-reservation tdmrep.json gives u: the first
// rule whose location matches (TDMRep section 6.1), else unset.
func (c *tdmrepCache) reservation(ctx context.Context, u *url.URL) (tdmValue, error) {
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
		if entry, err = c.fetch(ctx, origin); err != nil {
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
func (c *tdmrepCache) fetch(ctx context.Context, origin string) (tdmrepEntry, error) {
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
	resp, err := c.client.Do(req) //nolint:gosec // see NewRequestWithContext above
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
// robots.txt.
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
	return regexp.MustCompile(expr)
}

// BlockedError means a publisher's signal stopped a request: an opt-out
// (the source's events are dropped for that run, without falling back to
// the previous run's events, see app.Fetch) or a rate limit
// (BlockRateLimit, temporary, so the previous events are kept).
type BlockedError struct {
	Reason string // e.g. BlockRobots
	URL    string // the request that was not made
	Detail string
}

func (e *BlockedError) Error() string {
	return fmt.Sprintf("blocked (%s): %s: %s", e.Reason, e.URL, e.Detail)
}

// BlockReason returns the BlockedError.Reason in err's chain, or "".
func BlockReason(err error) string {
	var b *BlockedError
	if errors.As(err, &b) {
		return b.Reason
	}
	return ""
}
