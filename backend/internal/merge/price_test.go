package merge

import (
	"testing"

	"openlitfass/backend/internal/model"
)

// A source that knows no price (the default, {free: false, amount: null})
// neither turns a merged event free nor hides what another source states.
func TestMergeUnknownPrice(t *testing.T) {
	free := model.Price{Free: true}
	unknown := model.Price{}
	for _, tc := range []struct {
		name          string
		winner, other model.Price
		want          model.Price
	}{
		{"both unknown", unknown, unknown, unknown},
		{"stated free fills unknown", unknown, free, free},
		{"unknown keeps stated free", free, unknown, free},
	} {
		a := ev("a", "Film", "2026-03-01", "18:00")
		a.Price = tc.winner
		b := ev("b", "Film", "2026-03-01", "18:00")
		b.Price = tc.other
		if got := mergeCluster([]model.Event{a, b}).Price; got != tc.want {
			t.Errorf("%s: price = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
