package site

import (
	"errors"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestPageRendererReusesBuffer(t *testing.T) {
	tmpl := template.Must(template.New("page").Parse(`<p>{{.}}</p>`))
	dir := t.TempDir()
	var r pageRenderer

	for _, page := range []struct{ file, text string }{
		{"long.html", "a much longer first page"},
		{"short.html", "short"},
	} {
		dst := filepath.Join(dir, page.file)
		if err := r.render(tmpl, "page", page.text, dst); err != nil {
			t.Fatal(err)
		}
		if got, want := readFile(t, dst), "<p>"+page.text+"</p>"; got != want {
			t.Errorf("%s = %q, want %q", page.file, got, want)
		}
	}
}

func TestPageRendererTemplateErrorWritesNothing(t *testing.T) {
	tmpl := template.Must(template.New("page").Parse(`<p>start {{.Missing}}</p>`))
	dst := filepath.Join(t.TempDir(), "page.html")
	var r pageRenderer

	if err := r.render(tmpl, "page", struct{}{}, dst); err == nil {
		t.Fatal("no error for a failing template")
	}
	if _, err := os.Stat(dst); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat = %v, want no half-written page", err)
	}
}

func TestPageRendererReturnsWriteError(t *testing.T) {
	tmpl := template.Must(template.New("page").Parse(`<p></p>`))
	var r pageRenderer

	dst := filepath.Join(t.TempDir(), "missing", "page.html")
	if err := r.render(tmpl, "page", nil, dst); err == nil {
		t.Fatal("no error for an unwritable destination")
	}
}
