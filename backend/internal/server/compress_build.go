package server

import (
	"compress/gzip"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Files of these types are compressed after a build, the same set nginx
// and most CDNs compress. Images and fonts are compressed already.
var compressibleExt = map[string]bool{
	".html": true, ".css": true, ".js": true, ".mjs": true, ".json": true,
	".webmanifest": true, ".ics": true, ".svg": true, ".xml": true, ".txt": true,
}

// compressMinSize: below this a response fits into a packet or two either
// way, and gzip's overhead eats most of the saving.
const compressMinSize = 1024

// precompress writes name.gz next to every compressible file of a build
// that gets at least 10% smaller. serve then sends it to clients that
// accept gzip (serveFile), so compression costs CPU once per build rather
// than once per request. A file it cannot compress is simply served as it
// is.
func precompress(ctx context.Context, dir string) error {
	// One compressor for the whole build, reset for each file: a new one
	// allocates about 1 MB.
	zw, err := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
	if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !compressibleExt[filepath.Ext(p)] {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil || info.Size() < compressMinSize {
			return err
		}
		return gzipFile(zw, p, info)
	})
}

func gzipFile(zw *gzip.Writer, p string, info fs.FileInfo) error {
	tmp, size, err := gzipToTemp(zw, p)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmp) // not worth keeping, or failed
		}
	}()
	if size > info.Size()*9/10 {
		return nil
	}
	if err := os.Chmod(tmp, 0o644); err != nil { //nolint:gosec // served like every other file of the build
		return err
	}
	// Same Last-Modified for both encodings, so conditional and range
	// requests behave alike whichever one a client got.
	if err := os.Chtimes(tmp, info.ModTime(), info.ModTime()); err != nil {
		return err
	}
	if err := os.Rename(tmp, p+".gz"); err != nil {
		return err
	}
	keep = true
	return nil
}

// gzipToTemp compresses p into a temporary file next to it and returns
// its name and size; on error, nothing is left behind. It resets zw first.
func gzipToTemp(zw *gzip.Writer, p string) (string, int64, error) {
	src, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = src.Close() }() // opened read-only

	tmp, err := os.CreateTemp(filepath.Dir(p), ".gz-*")
	if err != nil {
		return "", 0, err
	}
	fail := func(err error) (string, int64, error) {
		_ = tmp.Close() // already failed; the file is removed
		_ = os.Remove(tmp.Name())
		return "", 0, err
	}
	zw.Reset(tmp)
	if _, err := io.Copy(zw, src); err != nil {
		return fail(err)
	}
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	info, err := tmp.Stat()
	if err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		return fail(err)
	}
	return tmp.Name(), info.Size(), nil
}
