package ics

import (
	"fmt"
	"time"
)

// ZoneCache keeps rendered VTIMEZONE blocks, so that calendars sharing a
// time zone and years compute its offset changes only once. The zero value
// is ready to use; it is not safe for concurrent use.
type ZoneCache struct{ blocks map[zoneKey][]byte }

type zoneKey struct {
	loc         *time.Location
	first, last int // years of the first and the last event
}

// write writes the VTIMEZONE for events between minDate and maxDate, from
// the cache if it holds it. A nil cache keeps nothing.
func (c *ZoneCache) write(w *lineWriter, loc *time.Location, minDate, maxDate string) {
	key := zoneKey{loc, parseDate(minDate).Year(), parseDate(maxDate).Year()}
	if c == nil {
		writeTimezone(w, key)
		return
	}
	block, ok := c.blocks[key]
	if !ok {
		bw := &lineWriter{}
		writeTimezone(bw, key)
		block = bw.buf.Bytes()
		if c.blocks == nil {
			c.blocks = map[zoneKey][]byte{}
		}
		c.blocks[key] = block
	}
	w.buf.Write(block)
}

// writeTimezone writes the VTIMEZONE that RFC 5545 requires for the TZID
// of timed events. It lists the zone's actual offset changes from the
// year before the first event to the end of the last event's year, read
// from Go's time zone data, so it is right for every zone and needs no
// rules table.
func writeTimezone(w *lineWriter, key zoneKey) {
	loc := key.loc
	from := time.Date(key.first-1, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(key.last+1, 1, 1, 0, 0, 0, 0, time.UTC)

	w.line("BEGIN:VTIMEZONE")
	w.prop("TZID", tzid(loc))
	ts := transitions(loc, from, to)
	if len(ts) == 0 {
		name, off := from.In(loc).Zone()
		writeObservance(w, "STANDARD", "19700101T000000", off, off, name)
	}
	for _, t := range ts {
		kind := "STANDARD"
		if t.dst {
			kind = "DAYLIGHT"
		}
		// DTSTART is the local time of the change, read with the offset
		// before it.
		onset := t.at.Add(time.Duration(t.from) * time.Second).UTC().Format("20060102T150405")
		writeObservance(w, kind, onset, t.from, t.to, t.name)
	}
	w.line("END:VTIMEZONE")
}

//nolint:revive // existing code over the size and complexity limits, reduced on its next change (#238)
func writeObservance(w *lineWriter, kind, dtstart string, from, to int, name string) {
	w.line("BEGIN:" + kind)
	w.prop("DTSTART", dtstart)
	w.prop("TZOFFSETFROM", offset(from))
	w.prop("TZOFFSETTO", offset(to))
	if name != "" && validTZID.MatchString(name) {
		w.prop("TZNAME", name)
	}
	w.line("END:" + kind)
}

type transition struct {
	at       time.Time // first instant with the new offset
	from, to int       // offsets in seconds east of UTC
	dst      bool
	name     string
}

// transitions finds every offset change in [from, to): hourly steps, then
// a binary search to the second.
func transitions(loc *time.Location, from, to time.Time) []transition {
	var out []transition
	_, prev := from.In(loc).Zone()
	for t := from; t.Before(to); t = t.Add(time.Hour) {
		next := t.Add(time.Hour)
		_, off := next.In(loc).Zone()
		if off == prev {
			continue
		}
		lo, hi := t, next
		for hi.Sub(lo) > time.Second {
			mid := lo.Add(hi.Sub(lo) / 2)
			if _, o := mid.In(loc).Zone(); o == prev {
				lo = mid
			} else {
				hi = mid
			}
		}
		name, _ := hi.In(loc).Zone()
		out = append(out, transition{at: hi, from: prev, to: off, dst: hi.In(loc).IsDST(), name: name})
		prev = off
	}
	return out
}

func offset(sec int) string {
	sign := '+'
	if sec < 0 {
		sign = '-'
		sec = -sec
	}
	h, m, s := sec/3600, sec/60%60, sec%60
	if s != 0 {
		return fmt.Sprintf("%c%02d%02d%02d", sign, h, m, s)
	}
	return fmt.Sprintf("%c%02d%02d", sign, h, m)
}
