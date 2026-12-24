package httpfetch

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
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
	// source scrapes (AsHTMLPage): feeds and APIs often carry a CMS
	// default "noindex" that only keeps the endpoint itself out of search
	// results. Directives addressed to openLitfass count everywhere.
	BlockNoindex = "noindex"
	// BlockAuth: the server answered 401 or 403 to a source without
	// credentials ("authEnv", credentials.go). openLitfass never works around an
	// access restriction, and there is no override.
	BlockAuth = "auth"
)

// headMaxBytes bounds how much of an HTML page is scanned for
// <meta> opt-outs; they belong in <head>.
const headMaxBytes = 1 << 20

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
		if c := CredentialsFrom(ctx); c != nil {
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
	if d := robotsTagOptOut(resp.Header.Values("X-Robots-Tag"), robotsAgentsFor(ctx)); d != "" {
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
func forgetCached(c *HTTPCache, req *http.Request) {
	if c != nil && cacheable(req) {
		c.remove(cacheKey(req))
	}
}

func isHTML(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && (mt == "text/html" || mt == "application/xhtml+xml")
}

// robotsAgents says which X-Robots-Tag directives apply to openLitfass.
type robotsAgents int

const (
	// ownToken: only directives prefixed with our product token
	// ("openlitfass: noindex").
	ownToken robotsAgents = iota
	// ownTokenOrUnprefixed: also unprefixed directives ("noindex").
	ownTokenOrUnprefixed
)

// robotsTagOptOut returns the first noindex, none or noarchive directive in
// X-Robots-Tag values that applies to openLitfass, as agents says.
// Directives for other crawlers ("googlebot: noindex") are skipped.
func robotsTagOptOut(values []string, agents robotsAgents) string {
	generic := agents == ownTokenOrUnprefixed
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
//
//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
//revive:disable:max-control-nesting accepted: nested too deeply, reduced when next changed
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

//revive:enable:max-control-nesting

type replayBody struct {
	io.Reader
	io.Closer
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
