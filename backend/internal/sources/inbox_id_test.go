package sources

import (
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"openlitfass/backend/internal/writer"
)

// publicIDs runs one inbox file through the inbox source and the writer and
// returns the public ids in date order. The test clock's day is testToday.
func publicIDs(t *testing.T, name, content string, l *slog.Logger) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	evs, err := newInboxSource(dir, "", testClock, l).Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out, err := writer.Write(filepath.Join(dir, "out", "events.json"), evs, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(out))
	for i, e := range out {
		ids[i] = e.ID
	}
	return ids
}

func TestInboxPublicIDComesFromFileName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, file, content string
		want                []string
	}{
		{"single date", "hoffest.json", `{"title": "Hoffest", "date": "2099-05-01"}`, []string{"hoffest"}},
		{"title and time changed", "hoffest.json", `{"title": "Sommerfest", "date": "2099-05-01", "startTime": "15:00"}`, []string{"hoffest"}},
		{"id field ignored", "hoffest.json", `{"id": "eigene-id", "title": "Hoffest", "date": "2099-05-01"}`, []string{"hoffest"}},
		{"id field of another type ignored", "hoffest.json", `{"id": 7, "title": "Hoffest", "date": "2099-05-01"}`, []string{"hoffest"}},
		{"repeating with id field", "markt.json", `{"id": "markt-x", "title": "Markt", "repeat": {"dates": ["2099-05-01", "2099-05-02"], "daysAhead": 40000}}`,
			[]string{"markt@2099-05-01", "markt@2099-05-02"}},
		{"underscore kept", "hof_fest-2.json", `{"title": "Hoffest", "date": "2099-05-01"}`, []string{"hof_fest-2"}},
		{"upper case and umlaut", "Frühlings Fest.json", `{"title": "Hoffest", "date": "2099-05-01"}`, []string{"fruehlings-fest-" + nameHash("Frühlings Fest")}},
		{"reserved for the app", "ueber.json", `{"title": "Hoffest", "date": "2099-05-01"}`, []string{"ueber-" + nameHash("ueber")}},
		{"reserved on Windows", "con.json", `{"title": "Hoffest", "date": "2099-05-01"}`, []string{"con-" + nameHash("con")}},
		{"no letters or digits", "🎉.json", `{"title": "Hoffest", "date": "2099-05-01"}`, []string{"termin-" + nameHash("🎉")}},
		{"long name", strings.Repeat("a", 150) + ".json", `{"title": "Hoffest", "date": "2099-05-01"}`,
			[]string{strings.Repeat("a", 100) + "-" + nameHash(strings.Repeat("a", 150))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := publicIDs(t, tt.file, tt.content, nil); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ids = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestInboxWarnsOncePerFileAboutID(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	l := slog.New(slog.NewTextHandler(&b, nil))

	publicIDs(t, "markt.json", `{"id": "x", "title": "Markt", "repeat": {"dates": ["2099-05-01", "2099-05-02"], "daysAhead": 40000}}`, l)

	if n := strings.Count(b.String(), `level=WARN msg="inbox file has an \"id\" field, ignored`); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, b.String())
	}
	if !strings.Contains(b.String(), "markt.json") {
		t.Errorf("warning does not name the file:\n%s", b.String())
	}
}
