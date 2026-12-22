// Package htmlsel is a small CSS selector engine on top of
// golang.org/x/net/html - just enough for scraping event listings with the
// "html" source type, without pulling in a full CSS/jQuery library.
//
// Supported:
//
//	tag  *  .class  #id  [attr]  [attr=value]  [attr~=word]  [attr*=part]
//	:first-of-type  :nth-of-type(n)
//	descendant ("a b") and child ("a > b") combinators
//
// Several simple selectors can be combined in one compound
// ("div.event.big[data-id]"). Selector lists (","), sibling combinators and
// other pseudo-classes are not supported and return an error.
package htmlsel
