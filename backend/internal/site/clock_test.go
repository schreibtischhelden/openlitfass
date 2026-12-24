package site

import (
	"path/filepath"
	"time"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/model"
)

// testLoc is the zone of the test instances unless they set "timezone".
var testLoc = func() *time.Location {
	loc, err := model.LoadLocation(model.DefaultTimezone)
	if err != nil {
		panic(err)
	}
	return loc
}()

// testNow is the time the test builds take as now.
var testNow = time.Date(2030, 6, 14, 12, 0, 0, 0, testLoc)

// fixedNow is the clock of the test builds.
func fixedNow() time.Time { return testNow }

// german are the texts of the shipped catalogue.
var german = func() *i18n.Catalogue {
	texts, err := i18n.Load(filepath.Join("..", "..", "..", "web"), "de")
	if err != nil {
		panic(err)
	}
	return texts
}()
