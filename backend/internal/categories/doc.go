// Package categories is the single canonical translation between an
// Event's Category string and the pictogram used to represent it in the
// frontend.
//
// This used to be hardcoded twice, independently: once as CATEGORY_MAP
// values in source configs (see <instance>/sources/), and once as a second
// table of icons in the front end, with nothing keeping the two in sync. This
// package became the single owner of that translation, and
// its data now lives in <instance>/categories.json rather than in Go
// source (see Load) - a plain JSON file is a much smaller, more obvious
// diff to review and edit by hand than a Go map literal, and it's the same
// format the file it ultimately produces (data/categories.json) already
// uses, so there's nothing new to learn.
//
// internal/writer writes the built result to data/categories.json on every
// run, and the front end (web/js/) only ever reads that file to render the category
// filter menu and event-card icons - it must not hardcode or invent icons
// of its own again. See https://docs.openlitfass.org/?page=categories for the full
// contract, including how this differs from
// <instance>/categories.json (the hand-edited input) below.
package categories
