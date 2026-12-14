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

func write(path string, perm fs.FileMode, fill func(*os.File) error) (err error) {
	if info, statErr := os.Stat(path); statErr == nil {
		perm = info.Mode().Perm()
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), tmpPattern)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	if err = fill(tmp); err != nil {
		return err
	}
	// Sync before the rename: without it the rename can reach the disk
	// before the data, which is the empty-file case this package exists for.
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	// CreateTemp creates the file with 0o600.
	if err = os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	// os.Rename replaces an existing target on Windows too (MoveFileEx with
	// MOVEFILE_REPLACE_EXISTING).
	return os.Rename(tmp.Name(), path)
}
