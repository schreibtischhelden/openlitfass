package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, tmpPattern))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) > 0 {
		t.Errorf("temporary files left behind: %v", matches)
	}
}

func TestWriteFileCreatesNewFileWithPerm(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.json")

	if err := WriteFile(path, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello\n" {
		t.Errorf("content = %q, want %q", got, "hello\n")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Errorf("perm = %v, want 0644", info.Mode().Perm())
		}
	}
	assertNoTempFiles(t, dir)
}

func TestWriteFileReplacesContentAndKeepsPerm(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source.json")
	if err := os.WriteFile(path, []byte("old content that is longer\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil { // umask may have cut the bits
		t.Fatal(err)
	}

	if err := WriteFile(path, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new\n" {
		t.Errorf("content = %q, want %q", got, "new\n")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o640 {
			t.Errorf("perm = %v, want the old 0640", info.Mode().Perm())
		}
	}
	assertNoTempFiles(t, dir)
}

func TestWriteFileFailureLeavesOldFileUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source.json")
	const old = `{"name":"musterstadt","url":"https://musterstadt.test"}` + "\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("disk full")

	err := write(path, 0o644, func(f *os.File) error {
		if _, err := f.WriteString(`{"name":"str`); err != nil {
			return err
		}
		return boom
	})

	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != old {
		t.Errorf("old file changed to %q", got)
	}
	assertNoTempFiles(t, dir)
}

func TestWriteFileMissingDirectory(t *testing.T) {
	dir := t.TempDir()

	err := WriteFile(filepath.Join(dir, "missing", "x.json"), []byte("x"), 0o644)

	if err == nil {
		t.Fatal("want an error for a missing directory")
	}
	assertNoTempFiles(t, dir)
}
