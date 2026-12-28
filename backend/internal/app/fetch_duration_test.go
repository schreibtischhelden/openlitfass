package app

import (
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

func TestDefaultDurations(t *testing.T) {
	of := defaultDurations([]config.Source{{Name: "cinema", DefaultDuration: 90}, {Name: "club"}}, 45)
	for source, want := range map[string]int{"cinema": 90, "club": 45, "inbox": 45} {
		if got := of(source); got != want {
			t.Errorf("defaultDurations(%q) = %d, want %d", source, got, want)
		}
	}
	e := model.Event{StartTime: "20:00"}
	e.AssumeDuration(of("club"))
	if e.AssumedDuration != 45 {
		t.Errorf("AssumedDuration = %d, want 45", e.AssumedDuration)
	}
}
