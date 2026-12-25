package server

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// keepModTimes sets the modification times of a new build from the build it
// replaces: serve answers conditional requests by them (Last-Modified,
// If-Modified-Since). A file with unchanged content keeps its time, so a
// revisit gets 304. A changed file is always newer than the one it replaces,
// also with a clock that was set back or two builds within one second:
// otherwise a client would keep its old copy.
//
// It has to run before precompress, which copies the times to the .gz files.
func keepModTimes(ctx context.Context, oldDir, newDir string) error {
	return filepath.WalkDir(newDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(newDir, p)
		if err != nil {
			return err
		}
		return keepModTime(filepath.Join(oldDir, rel), p)
	})
}

func keepModTime(oldPath, newPath string) error {
	oldInfo, err := os.Stat(oldPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	newInfo, err := os.Stat(newPath)
	if err != nil {
		return err
	}
	mod := oldInfo.ModTime()
	same, err := sameContent(oldPath, newPath, oldInfo.Size(), newInfo.Size())
	if err != nil {
		return err
	}
	if !same {
		// HTTP dates have whole seconds.
		if newInfo.ModTime().Unix() > mod.Unix() {
			return nil
		}
		mod = mod.Add(time.Second)
	}
	return os.Chtimes(newPath, time.Time{}, mod) // zero: access time unchanged
}

func sameContent(a, b string, sizeA, sizeB int64) (bool, error) {
	if sizeA != sizeB {
		return false, nil
	}
	x, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	y, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(x, y), nil
}
