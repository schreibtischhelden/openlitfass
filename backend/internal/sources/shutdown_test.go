package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openlitfass/backend/internal/model"
)

type failingSource struct{ err error }

func (failingSource) Name() string { return "x" }
func (f failingSource) Fetch(context.Context) ([]model.Event, error) {
	return nil, f.err
}

func TestStatusTrackingRecordsNothingOnShutdown(t *testing.T) {
	tests := []struct {
		name       string
		cancel     func(context.CancelCauseFunc)
		wantStatus bool
	}{
		{"shutdown", func(c context.CancelCauseFunc) { c(ErrShutdown) }, false},
		{"other cancellation", func(c context.CancelCauseFunc) { c(nil) }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			path := filepath.Join(t.TempDir(), "x.json")
			const content = `{"type":"json","url":"http://example.invalid/"}`
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancelCause(context.Background())
			tt.cancel(cancel)
			child, stop := context.WithTimeout(ctx, time.Minute)
			defer stop()

			// Act
			_, err := withStatusTracking(failingSource{context.Canceled}, path, nil, nil).Fetch(child)

			// Assert
			if err == nil {
				t.Fatal("want the error passed through")
			}
			got, _ := os.ReadFile(path)
			if changed := string(got) != content; changed != tt.wantStatus {
				t.Errorf("source file changed = %t, want %t:\n%s", changed, tt.wantStatus, got)
			}
		})
	}
}
