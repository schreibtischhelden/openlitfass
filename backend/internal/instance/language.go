package instance

// DefaultLanguage is the language of an instance that sets none.
const DefaultLanguage = "en"

// InterfaceLanguages returns the languages the core ships interface texts
// for, as primary subtags. A new catalogue is added here.
func InterfaceLanguages() []string { return []string{"de", "en"} }
