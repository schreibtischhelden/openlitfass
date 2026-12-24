package merge

import (
	"slices"
	"testing"

	"openlitfass/backend/internal/model"
)

func inboxAndFeed(feedTitle string) []model.Event {
	ev := func(source, id, title string) model.Event {
		return model.Event{ID: id, Title: title, Date: "2099-05-01", StartTime: "15:00", Source: model.SourceRef{Name: source, SourceID: "x"}}
	}
	return []model.Event{ev("inbox", "hoffest", "Hoffest im Kiez"), ev("feed", "", feedTitle)}
}

func TestMergedEventKeepsInboxID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, feedTitle string
		priority        map[string]int
	}{
		{"inbox wins", "Hoffest im Kiez", nil},
		{"feed wins", "Hoffest im Kiez", map[string]int{"feed": 1}},
		{"fuzzy, feed wins", "Großes Hoffest im Kiez", map[string]int{"feed": 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Fuzzy(AcrossSources(inboxAndFeed(tt.feedTitle), tt.priority), tt.priority)
			CleanAliases(got)
			if len(got) != 1 || got[0].ID != "hoffest" || slices.Contains(got[0].Aliases, "hoffest") {
				t.Errorf("events = %+v, want one with id hoffest", got)
			}
		})
	}
}

func TestKeepPreviousIDsOfInboxEvent(t *testing.T) {
	t.Parallel()
	now := model.Event{ID: "hoffest", Title: "Hoffest", Date: "2099-05-01", Source: model.SourceRef{Name: "inbox"}, Sources: []string{"inbox"}}
	old := EventID(MatchKey(now), now.Title)
	prev := []model.Event{{ID: old, Title: "Hoffest", Date: "2099-05-01", Aliases: []string{"older-id"}}}
	events := []model.Event{now}

	KeepPreviousIDs(events, prev)
	CleanAliases(events)

	want := []string{old, "older-id"}
	slices.Sort(want)
	if !slices.Equal(events[0].Aliases, want) {
		t.Errorf("aliases = %v, want %v", events[0].Aliases, want)
	}
}
