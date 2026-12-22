package days_test

import (
	"fmt"
	"time"

	"openlitfass/backend/internal/days"
)

func ExampleParsePattern() {
	p, err := days.ParsePattern("12-24")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(p.Matches(time.Date(2026, time.December, 24, 12, 0, 0, 0, time.UTC)))
	fmt.Println(p.Matches(time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC)))
	// Output:
	// true
	// false
}

func ExampleParsePattern_easter() {
	p, _ := days.ParsePattern("easter-2")
	fmt.Println(p.Matches(time.Date(2026, time.April, 3, 0, 0, 0, 0, time.UTC)))
	// Output: true
}
