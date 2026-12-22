package model

import (
	"fmt"
	"time"
)

// LoadLocation loads the instance timezone name (instance.json
// "timezone"); an empty name is DefaultTimezone.
func LoadLocation(name string) (*time.Location, error) {
	if name == "" {
		name = DefaultTimezone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("unknown time zone %q", name)
	}
	return loc, nil
}

// Clock tells the current time and the instance's timezone: every event's
// Date/StartTime/EndTime is wall-clock time in Loc, and "today" is the
// date of Now in Loc. Code that decides by the current time takes a Clock
// instead of calling time.Now, so tests can fix the time.
type Clock struct {
	// Loc is the instance timezone (see LoadLocation).
	Loc *time.Location
	// Now returns the current time; time.Now in production.
	Now func() time.Time
}

// SystemClock is the clock of production code: time.Now in loc.
func SystemClock(loc *time.Location) Clock {
	return Clock{Loc: loc, Now: time.Now}
}

// FixedClock is a clock that always returns t, in loc.
func FixedClock(loc *time.Location, t time.Time) Clock {
	return Clock{Loc: loc, Now: func() time.Time { return t }}
}

// Frozen returns a clock fixed at the current time of c, so everything a
// single fetch or build does agrees on "now" (e.g. Event.LastSeen).
func (c Clock) Frozen() Clock {
	return FixedClock(c.Loc, c.Now())
}

// LocalNow is the current time in Loc.
func (c Clock) LocalNow() time.Time {
	return c.Now().In(c.Loc)
}

// Today is the current date in Loc (YYYY-MM-DD).
func (c Clock) Today() string {
	return c.LocalNow().Format("2006-01-02")
}

// LocalParts converts t to Loc and splits it into the date (YYYY-MM-DD)
// and clock time (HH:MM) strings the frontend expects for Event.Date /
// Event.StartTime / Event.EndTime.
func (c Clock) LocalParts(t time.Time) (date, clock string) {
	return LocalParts(t, c.Loc)
}

// LocalParts converts t to loc and splits it into date and clock time,
// like Clock.LocalParts.
func LocalParts(t time.Time, loc *time.Location) (date, clock string) {
	lt := t.In(loc)
	return lt.Format("2006-01-02"), lt.Format("15:04")
}
