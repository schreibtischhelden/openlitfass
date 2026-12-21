package config

// MatchRule is one entry of SourceConfig.Include / Exclude: Regex is
// matched against the event field named by Field.
type MatchRule struct {
	Field string `json:"field"`
	Regex string `json:"regex"`
}

// CategoryFilter works on the source's own category names (after
// CategorySeparator, before CategoryMap), compared case-insensitively.
// Deny and Allow run first and decide whether the event is taken at all; a
// dropped event is not processed further. Include and Exclude then decide
// which categories the event gets.
type CategoryFilter struct {
	// Deny drops events with any of these categories. "" stands for an
	// event without categories.
	Deny []string `json:"deny,omitempty"`
	// Allow keeps an event that Deny would drop if it has any of these
	// categories. On its own it filters nothing.
	Allow []string `json:"allow,omitempty"`
	// Include keeps only these categories on the event.
	Include []string `json:"include,omitempty"`
	// Exclude removes these categories from the event; the event stays,
	// also when no category is left.
	Exclude []string `json:"exclude,omitempty"`
}

// CategoryAttributes are set on every event that has the category. They
// only ever switch an attribute on, never off.
type CategoryAttributes struct {
	FamilyFriendly bool `json:"familyFriendly,omitempty"`
}

// CategoryRule is one entry of SourceConfig.CategoryRules: if Regex matches
// the event field named by Field, the event gets Category.
type CategoryRule struct {
	Field    string `json:"field"`
	Regex    string `json:"regex"`
	Category string `json:"category"`
}
