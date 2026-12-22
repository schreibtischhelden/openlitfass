package mapping

import (
	"fmt"
	"strconv"
	"testing"
	"time"
)

// BenchmarkMap maps 200 items of a JSON or RSS source whose rules use regexes.
func BenchmarkMap(b *testing.B) {
	m := &SourceMapping{
		SourceID:     FieldRule{Path: "id"},
		Title:        FieldRule{Path: "title", Regex: `^(?:Konzert: )?(?P<value>.+)$`},
		Description:  FieldRule{Path: "text"},
		Category:     FieldRule{Path: "category", Regex: `^(\w+)`},
		LocationName: FieldRule{Path: "venue", Regex: `^([^,]+)`},
		Start:        FieldRule{Path: "start", Format: "2006-01-02T15:04:05"},
		Date:         FieldRule{Path: "start", Regex: `^(\d{4}-\d{2}-\d{2})`},
		StartTime:    FieldRule{Path: "text", Regex: `Beginn (?P<value>\d{2}:\d{2})`},
		Price: PriceRule{
			AmountPath: "text", AmountRegex: `(?i)eintritt\W{0,3}(frei)|(\d+(?:,\d+)?)\s*€`,
			UnknownIfMissing: true,
		},
	}
	if err := m.Compile(); err != nil {
		b.Fatal(err)
	}
	items := make([]interface{}, 200)
	for i := range items {
		items[i] = map[string]interface{}{
			"id":       strconv.Itoa(i),
			"title":    fmt.Sprintf("Konzert: Band %d", i),
			"text":     "Einlass 18:00, Beginn 19:00, Eintritt 12,50 € an der Abendkasse",
			"category": "Musik, Live",
			"venue":    "Brotfabrik, Caligariplatz 1",
			"start":    "2026-12-24T19:00:00",
		}
	}
	now := time.Now()
	b.ReportAllocs()
	for b.Loop() {
		for _, it := range items {
			BuildEvent(it, m, "bench", now)
		}
	}
}
