// Package atomicfile replaces files so that a crash or a full disk never
// leaves them truncated: the new content goes to a temporary file in the
// same directory, which is then renamed over the old one. Readers see
// either the old or the new content, never a mix or an empty file.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// tmpPattern names the temporary file; the leading dot keeps it out of
// loaders that only pick up "*.json".
const tmpPattern = ".atomicfile-*.tmp"

// WriteFile writes data to path atomically. An existing file keeps its
// permission bits; a new one gets perm. The directory must exist.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	return write(path, perm, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	})
}

func write(path string, perm fs.FileMode, fill func(*os.File) error) error {
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), tmpPattern)
	if err != nil {
		return err
	}
	err = fill(tmp)
	// Sync before the rename: without it the rename can reach the disk
	// before the data, which is the empty-file case this package exists for.
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	// CreateTemp creates the file with 0o600.
	if err == nil {
		err = os.Chmod(tmp.Name(), perm)
	}
	// os.Rename replaces an existing target on Windows too (MoveFileEx with
	// MOVEFILE_REPLACE_EXISTING).
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
