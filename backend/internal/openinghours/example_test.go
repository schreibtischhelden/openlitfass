package openinghours_test

import (
	"fmt"

	"openlitfass/backend/internal/openinghours"
)

func ExampleParse() {
	rules, err := openinghours.Parse("Mo-Fr 10:00-18:00; PH off")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(len(rules), openinghours.HasPH(rules))
	// Output: 2 true
}

func ExampleSchema() {
	rules, _ := openinghours.Parse("Mo-Fr 10:00-18:00; Sa 10:00-14:00")
	fmt.Println(openinghours.Schema(rules))
	// Output: [Mo-Fr 10:00-18:00 Sa 10:00-14:00]
}
