package sources

import (
	"time"

	"openlitfass/backend/internal/model"
)

// testLoc is the zone of the tests unless they say otherwise.
var testLoc = mustLoadLocation(model.DefaultTimezone)

func mustLoadLocation(name string) *time.Location {
	loc, err := model.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// fixedClock is a clock in testLoc that always returns t.
func fixedClock(t time.Time) model.Clock {
	return model.FixedClock(testLoc, t)
}

// liveClock is the production clock in testLoc, for tests whose fixtures
// are relative to the current time.
var liveClock = model.SystemClock(testLoc)

// testNow is the time the tests with a fixed clock take as now.
var testNow = time.Date(2030, 6, 14, 12, 0, 0, 0, testLoc)

// testClock is the fixed clock at testNow.
var testClock = fixedClock(testNow)
