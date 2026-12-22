package sources

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/htmlsel"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/mapping"
)

type compiledCollect struct {
	rule config.CollectRule
	re   *regexp.Regexp
}

func compileCollect(name string, r config.CollectRule) (compiledCollect, error) {
	c := compiledCollect{rule: r}
	if r.Regex != "" {
		re, err := regexp.Compile(r.Regex)
		if err != nil {
			return c, fmt.Errorf("collect %q: regex: %w", name, err)
		}
		c.re = re
	}
	return c, nil
}

// finish applies regex and split to raw values, trims them, drops empty
// ones and removes duplicates.
func (c compiledCollect) finish(raw []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range raw {
		if c.re != nil {
			v = mapping.RegexValue(c.re, v)
		}
		parts := []string{v}
		if c.rule.Split != "" {
			parts = strings.Split(v, c.rule.Split)
		}
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func collectHTML(body []byte, pageURL string, rules map[string]config.CollectRule) (map[string][]string, error) {
	if err := checkMarkupSize(body, maxHTMLTags); err != nil {
		return nil, err
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("parse html: %w", err)
	}
	base, _ := url.Parse(pageURL)
	out := make(map[string][]string, len(rules))
	for name, r := range rules {
		if r.Selector == "" {
			return nil, fmt.Errorf("collect %q: \"selector\" is required", name)
		}
		sel, err := htmlsel.Parse(r.Selector)
		if err != nil {
			return nil, fmt.Errorf("collect %q: %w", name, err)
		}
		cc, err := compileCollect(name, r)
		if err != nil {
			return nil, err
		}
		var raw []string
		for _, n := range sel.QueryAll(doc) {
			v := htmlsel.Text(n)
			if r.Attr != "" {
				v = strings.TrimSpace(htmlsel.Attr(n, r.Attr))
				if v != "" && base != nil && (r.Attr == "href" || r.Attr == "src") {
					if abs, err := base.Parse(v); err == nil {
						v = abs.String()
					}
				}
			}
			raw = append(raw, v)
		}
		out[name] = cc.finish(raw)
	}
	return out, nil
}

func collectJSON(body []byte, rules map[string]config.CollectRule) (map[string][]string, error) {
	if err := checkJSONSize(body); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // keep ids like 21063490 from turning into 2.106349e+07
	var root interface{}
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("parse json: %w", err)
	}
	out := make(map[string][]string, len(rules))
	for name, r := range rules {
		if r.Path == "" {
			return nil, fmt.Errorf("collect %q: \"path\" is required", name)
		}
		cc, err := compileCollect(name, r)
		if err != nil {
			return nil, err
		}
		var raw []string
		for _, v := range mapping.Values(root, strings.Split(r.Path, ".")) {
			raw = append(raw, mapping.String(v, ""))
		}
		out[name] = cc.finish(raw)
	}
	return out, nil
}

// checkCollectedLink returns an *OffHostError if link, a whole URL taken
// from the page at from, leaves that page's host. An empty from means the
// URL was not collected.
func checkCollectedLink(from, link string) error {
	if from == "" {
		return nil
	}
	return httpfetch.CheckFollowUpURL("collected link", from, from, link)
}
