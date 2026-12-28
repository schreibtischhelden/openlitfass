package model

// DurationStep is what an assumed duration is rounded up to, in minutes.
const DurationStep = 15

// MaxDuration is the longest duration taken, in minutes: one day.
const MaxDuration = 24 * 60

// AssumeDuration sets AssumedDuration for an event that starts at a time but
// has no end: the duration read from its source, else fallback (minutes, 0 =
// none), rounded up to full steps. For every other event it is cleared.
func (e *Event) AssumeDuration(fallback int) {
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
	e.AssumedDuration = (min(minutes, MaxDuration) + DurationStep - 1) / DurationStep * DurationStep
}
