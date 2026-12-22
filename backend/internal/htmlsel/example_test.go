package htmlsel_test

import (
	"fmt"
	"strings"

	"golang.org/x/net/html"

	"openlitfass/backend/internal/htmlsel"
)

func ExampleSelector_QueryAll() {
	doc, _ := html.Parse(strings.NewReader(`<ul><li class="event">Concert</li><li>Other</li><li class="event">Market</li></ul>`))
	sel := htmlsel.MustParse("ul > li.event")

	for _, n := range sel.QueryAll(doc) {
		fmt.Println(htmlsel.Text(n))
	}
	// Output:
	// Concert
	// Market
}

func ExampleParse_unsupported() {
	_, err := htmlsel.Parse("a, b")
	fmt.Println(err != nil)
	// Output: true
}
