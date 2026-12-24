package model

import "regexp"

var usableID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,150}(@[0-9]{4}-[0-9]{2}-[0-9]{2})?$`)

// UsableID reports whether an event id can serve as link anchor and file
// name: the slugs of merge.EventID and of the inbox, the latter with
// "@<date>" for repeating files. It never contains a path separator or a
// leading dot.
func UsableID(id string) bool {
	return usableID.MatchString(id)
}
