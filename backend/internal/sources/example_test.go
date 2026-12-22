package sources

import (
	"context"
	"testing"
)

// The template in example.go is not registered in All(); this test keeps it
// compiling and producing an event that a copied source could start from.
func TestExampleSourceTemplate(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newExampleSource(testClock)

	// Act
	evs, err := s.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 {
		t.Fatalf("got %d events, want 1", len(evs))
	}
	e := evs[0]
	if e.Title == "" || e.Date != "2030-06-16" || e.StartTime == "" || e.EndTime == "" {
		t.Errorf("incomplete event %+v", e)
	}
	if e.Source.Name != s.Name() || e.Source.SourceID == "" {
		t.Errorf("source reference %+v, want name %q and an id", e.Source, s.Name())
	}
}
