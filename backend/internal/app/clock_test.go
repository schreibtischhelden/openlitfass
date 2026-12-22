package app

import "time"

// testNow is the time the test runs take as now.
var testNow = time.Date(2030, 6, 14, 12, 0, 0, 0, time.UTC)

// fixedNow is the clock of the test runs.
func fixedNow() time.Time { return testNow }
