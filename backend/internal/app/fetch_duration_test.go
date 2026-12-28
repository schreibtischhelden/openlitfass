package app

import (
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

func TestShowEstimatedEnds(t *testing.T) {
	no := false
	of := showEstimatedEnds([]config.Source{{Name: "cinema", ShowEstimatedEnd: &no}, {Name: "club"}}, true)
	for source, want := range map[string]bool{"cinema": false, "club": true, "inbox": true} {
		if got := of(source); got != want {
			t.Errorf("showEstimatedEnds(%q) = %t, want %t", source, got, want)
		}
	}
}

func TestDefaultDurations(t *testing.T) {
	of := defaultDurations([]config.Source{{Name: "cinema", DefaultDuration: 90}, {Name: "club"}}, 45)
	for source, want := range map[string]int{"cinema": 90, "club": 45, "inbox": 45} {
		if got := of(source); got != want {
			t.Errorf("defaultDurations(%q) = %d, want %d", source, got, want)
		}
	}
	e := model.Event{StartTime: "20:00"}
	e.AssumeDuration(of("club"), model.DurationStep)
	if e.AssumedDuration != 45 {
		t.Errorf("AssumedDuration = %d, want 45", e.AssumedDuration)
	}
}

func TestDurationSteps(t *testing.T) {
	none := 0
	of := durationSteps([]config.Source{{Name: "cinema", DurationStep: &none}, {Name: "club"}}, 30)
	for source, want := range map[string]int{"cinema": 0, "club": 30, "inbox": 30} {
		if got := of(source); got != want {
			t.Errorf("durationSteps(%q) = %d, want %d", source, got, want)
		}
	}
}
