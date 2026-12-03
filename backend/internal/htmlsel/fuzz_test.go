package htmlsel

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

var selectorSeeds = []string{
	"h2", "div.item", "#list .item", "#list > .item", "div.item.big",
	"a[href]", "[data-id=1]", `a[class~="more"]`, "a[href*='/e/']",
	"p:nth-of-type(2)", "p:first-of-type strong", ".headline p:nth-of-type(3) strong",
	"", ">", "a >", "a > > b", ".", "#", "[", "[]", ":hover", ":nth-of-type(0)",
	":nth-of-type(x)", "a\tb\nc", "A.B#C[D=E]:first-of-type",
}

// FuzzParse feeds arbitrary selector strings (they come from source files,
// which presets and contributors write) to Parse.
func FuzzParse(f *testing.F) {
	for _, s := range selectorSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		sel, err := Parse(src)
		if err != nil {
			return
		}
		if sel.String() != src {
			t.Errorf("String() = %q, want %q", sel.String(), src)
		}
		if len(sel.steps) == 0 {
			t.Errorf("Parse(%q) succeeded without steps", src)
		}
	})
}

// FuzzQueryAll matches selectors against arbitrary, possibly broken HTML
// from the web and checks the results are distinct descendants of the root.
func FuzzQueryAll(f *testing.F) {
	for _, s := range selectorSeeds {
		f.Add(s, page)
	}
	f.Add("p", "<p><p><p>")
	f.Add("table td", "<table><tr><td>a<td>b</table>")
	f.Fuzz(func(t *testing.T, src, body string) {
		sel, err := Parse(src)
		if err != nil {
			return
		}
		root, err := html.Parse(strings.NewReader(body))
		if err != nil {
			return
		}
		seen := map[*html.Node]bool{}
		for _, n := range sel.QueryAll(root) {
			if n == root || seen[n] {
				t.Fatalf("QueryAll returned root or a duplicate for %q", src)
			}
			seen[n] = true
			if !isDescendant(n, root) {
				t.Fatalf("QueryAll returned a node outside root for %q", src)
			}
			_ = Text(n)
			_ = InnerHTML(n)
		}
		if first := sel.Query(root); first != nil && !seen[first] {
			t.Fatalf("Query result not in QueryAll for %q", src)
		}
	})
}

func isDescendant(n, root *html.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p == root {
			return true
		}
	}
	return false
}
