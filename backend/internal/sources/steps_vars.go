package sources

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
)

// defaultStepDays is the length of the {today}..{until} window when a
// source sets no daysAhead.
const defaultStepDays = 30

// monthsVar is the built-in variable listing the months the
// {today}..{until} window touches (YYYY-MM). With "forEach": {"var":
// "months"} each request also gets {year}, {month} and {month2} of its
// month, for exports that are paged by month.
const monthsVar = "months"

// baseVars are the placeholders available without any step: {today} and
// {until} (today + daysAhead, instance-local, YYYY-MM-DD) and the list
// "months" (see monthsVar). now is in the instance timezone.
func baseVars(daysAhead int, now time.Time) map[string][]string {
	if daysAhead <= 0 {
		daysAhead = defaultStepDays
	}
	today := now
	until := today.AddDate(0, 0, daysAhead)
	return map[string][]string{
		"today":   {today.Format("2006-01-02")},
		"until":   {until.Format("2006-01-02")},
		monthsVar: windowMonths(today, until),
	}
}

// windowMonths lists every month from from's month to until's month,
// both included, as YYYY-MM.
func windowMonths(from, until time.Time) []string {
	month := func(t time.Time) time.Time {
		y, m, _ := t.Date()
		return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	}
	var out []string
	for cur, last := month(from), month(until); !cur.After(last); cur = cur.AddDate(0, 1, 0) {
		out = append(out, cur.Format("2006-01"))
	}
	return out
}

// monthVars returns a copy of vars with {year}, {month} (1-12) and
// {month2} (01-12) of item, a value of monthsVar.
func monthVars(vars map[string][]string, item string) (map[string][]string, error) {
	t, err := time.Parse("2006-01", item)
	if err != nil {
		return nil, fmt.Errorf("forEach %q: %q is not a month (YYYY-MM)", monthsVar, item)
	}
	out := make(map[string][]string, len(vars)+3)
	for k, v := range vars {
		out[k] = v
	}
	out["year"] = []string{t.Format("2006")}
	out["month"] = []string{t.Format("1")}
	out["month2"] = []string{t.Format("01")}
	return out, nil
}

var urlPlaceholderRe = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// wholePlaceholder returns the name of the placeholder tmpl consists of
// entirely ("{item}" gives "item"), else "".
func wholePlaceholder(tmpl string) string {
	if m := urlPlaceholderRe.FindStringSubmatch(tmpl); len(m) == 2 && m[0] == tmpl {
		return m[1]
	}
	return ""
}

// expandURL replaces {name} by the first value of vars[name] (or by item
// for {item}). A placeholder that is the whole URL is inserted as it is (a
// collected link); everywhere else values are query-escaped. Unknown
// placeholders are an error, so a typo doesn't turn into a request to a
// wrong URL.
func expandURL(tmpl string, vars map[string][]string, item *string) (string, error) {
	if tmpl == "" {
		return "", errors.New(`"url" is empty`)
	}
	whole := urlPlaceholderRe.FindString(tmpl) == tmpl
	var missing []string
	out := urlPlaceholderRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		name := m[1 : len(m)-1]
		var v string
		switch vals, ok := vars[name]; {
		case name == "item" && item != nil:
			v = *item
		case ok && len(vals) > 0:
			v = vals[0]
		default:
			missing = append(missing, m)
			return m
		}
		if whole {
			return v
		}
		return url.QueryEscape(v)
	})
	if len(missing) > 0 {
		hint := ""
		for _, m := range missing {
			if m == "{year}" || m == "{month}" || m == "{month2}" {
				hint = ` ({year}, {month} and {month2} need "forEach": {"var": "months"})`
				break
			}
		}
		return "", fmt.Errorf("url %q: unknown placeholder %s%s", tmpl, strings.Join(missing, ", "), hint)
	}
	return out, nil
}

// mainURLs returns the URLs of the main request: one, or one per forEach
// value or batch.
//
//nolint:funlen,gocognit,nestif // existing code over the size and complexity limits, reduced on its next change (#238)
func mainURLs(cfg *config.SourceConfig, vars map[string][]string) ([]string, error) {
	fe := cfg.ForEach
	if fe == nil {
		u, err := expandURL(cfg.URL, vars, nil)
		if err != nil {
			return nil, err
		}
		return []string{u}, nil
	}

	vals, ok := vars[fe.Var]
	if !ok {
		return nil, fmt.Errorf("forEach: no variable %q (collect it in a step)", fe.Var)
	}

	if fe.Param == "" {
		if fe.Var == monthsVar {
			if !strings.Contains(cfg.URL, "{item}") && !strings.Contains(cfg.URL, "{year}") {
				return nil, errors.New(`forEach "months" without "param" needs {year} or {item} in "url"`)
			}
		} else if !strings.Contains(cfg.URL, "{item}") {
			return nil, errors.New(`forEach without "param" needs {item} in "url"`)
		}
		urls := make([]string, 0, len(vals))
		for i := range vals {
			itemVars := vars
			if fe.Var == monthsVar {
				var err error
				if itemVars, err = monthVars(vars, vals[i]); err != nil {
					return nil, err
				}
			}
			u, err := expandURL(cfg.URL, itemVars, &vals[i])
			if err != nil {
				return nil, err
			}
			urls = append(urls, u)
		}
		return urls, nil
	}

	base, err := expandURL(cfg.URL, vars, nil)
	if err != nil {
		return nil, err
	}
	batch := fe.Batch
	if batch <= 0 {
		batch = 1
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
		if strings.HasSuffix(base, "?") || strings.HasSuffix(base, "&") {
			sep = ""
		}
	}
	key := url.QueryEscape(fe.Param)
	var urls []string
	for start := 0; start < len(vals); start += batch {
		end := min(start+batch, len(vals))
		var b strings.Builder
		b.WriteString(base)
		for i, v := range vals[start:end] {
			if i == 0 {
				b.WriteString(sep)
			} else {
				b.WriteByte('&')
			}
			b.WriteString(key)
			b.WriteByte('=')
			b.WriteString(url.QueryEscape(v))
		}
		urls = append(urls, b.String())
	}
	return urls, nil
}
