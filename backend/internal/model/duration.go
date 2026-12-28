package model

import "time"

// DurationStep is what an assumed duration is rounded up to by default, in
// minutes ("durationStep").
const DurationStep = 15

// MaxDurationStep and MaxDurationExtra bound "durationStep" and
// "durationExtra", in minutes.
const (
	MaxDurationStep  = 240
	MaxDurationExtra = 240
)

// MaxDuration is the longest duration taken, in minutes: one day.
const MaxDuration = 24 * 60

// ShownEnd is the end time the site shows: that of the source, else, where
// ShowEstimatedEnd is set, the start plus the assumed duration; "" for none.
func (e *Event) ShownEnd() string {
	if e.EndTime != "" || !e.ShowEstimatedEnd || e.AssumedDuration <= 0 {
		return e.EndTime
	}
	start, err := time.Parse("15:04", e.StartTime)
	if err != nil {
		return ""
	}
	return start.Add(time.Duration(e.AssumedDuration) * time.Minute).Format("15:04")
}

// AssumeDuration sets AssumedDuration for an event that starts at a time but
// has no end: the duration read from its source, else fallback (minutes, 0 =
// none), rounded up to full steps of step minutes (0 or less = not rounded).
// For every other event it is cleared.
func (e *Event) AssumeDuration(fallback, step int) {
	if e.StartTime == "" || e.EndTime != "" {
		e.AssumedDuration = 0
		return
	}
	minutes := e.AssumedDuration
	if minutes <= 0 {
		minutes = fallback
	}
	if minutes <= 0 {
		e.AssumedDuration = 0
		return
	}
	minutes = min(minutes, MaxDuration)
	if step > 0 {
		step = min(step, MaxDurationStep)
		minutes = min((minutes+step-1)/step*step, MaxDuration)
	}
	e.AssumedDuration = minutes
}
