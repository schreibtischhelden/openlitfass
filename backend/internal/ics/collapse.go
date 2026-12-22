package ics

import (
	"sort"
	"strconv"
	"strings"

	"openlitfass/backend/internal/model"
)

// minSeries is the fewest days that become a series.
const minSeries = 3

// collapse turns daily repeats into one VEVENT each. Some sources report
// an exhibition or opening hours as one event per day (one exhibition 94
// times in 90 days, see #63); the app keeps them as they are, but a
// calendar app should show one entry instead of dozens.
//
// Events with the same title, place, start and end time on at least
// minSeries different days, of which no more are missing between the
// first and the last day than take place, become
//
//   - a date span (DTSTART/DTEND as dates) if they are all-day and no day
//     is missing,
//   - otherwise a daily RRULE whose missing days are EXDATEs.
//
// Cancelled events are never part of a series: they stay single events
// with STATUS:CANCELLED, and their day is missing from the series. The
// first event of a series supplies its description, link and attributes.
//
//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func collapse(events []model.Event) []item {
	groups := map[string][]int{}
	var order []string
	var out []item
	for i, e := range events {
		if e.Cancelled {
			out = append(out, item{Event: e})
			continue
		}
		k := seriesKey(e)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], i)
	}
	for _, k := range order {
		idx := groups[k]
		sort.SliceStable(idx, func(a, b int) bool { return events[idx[a]].Date < events[idx[b]].Date })
		dates := make([]string, len(idx))
		unique := true
		for n, i := range idx {
			dates[n] = events[i].Date
			if n > 0 && dates[n] == dates[n-1] {
				unique = false
			}
		}
		if !unique || len(dates) < minSeries {
			for _, i := range idx {
				out = append(out, item{Event: events[i]})
			}
			continue
		}
		span := daysBetween(dates[0], dates[len(dates)-1]) + 1
		if missing := span - len(dates); missing > len(dates) {
			for _, i := range idx {
				out = append(out, item{Event: events[i]})
			}
			continue
		}
		first := events[idx[0]]
		out = append(out, item{
			Event: first,
			UID:   "serie-" + shortHash(k),
			Dates: dates,
			Span:  clock(first.StartTime) == "" && span == len(dates),
		})
	}
	return out
}

func seriesKey(e model.Event) string {
	place := e.PlaceID
	if place == "" {
		place = strings.ToLower(strings.Join(strings.Fields(e.Location.Name), " "))
	}
	return strings.Join([]string{model.NormalizeTitle(e.Title), place, clock(e.StartTime), clock(e.EndTime), strconv.FormatBool(e.SoldOut)}, "|")
}
