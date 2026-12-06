package sources

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// zeros is an endless body that counts how much of it was read.
type zeros struct{ read int64 }

func (z *zeros) Read(p []byte) (int, error) {
	clear(p)
	z.read += int64(len(p))
	return len(p), nil
}

func TestReadBodyAcceptsABodyUpToTheLimit(t *testing.T) {
	// Arrange
	body := io.LimitReader(&zeros{}, maxResponseBody)

	// Act
	got, err := readBody(body)

	// Assert
	if err != nil || len(got) != maxResponseBody {
		t.Errorf("readBody = %d bytes, %v; want %d bytes and no error", len(got), err, maxResponseBody)
	}
}

func TestReadBodyRejectsABodyAboveTheLimit(t *testing.T) {
	// Arrange
	body := io.LimitReader(&zeros{}, maxResponseBody+1)

	// Act
	got, err := readBody(body)

	// Assert
	if !errors.Is(err, errResponseTooLarge) || got != nil {
		t.Errorf("readBody = %d bytes, %v; want no bytes and %v", len(got), err, errResponseTooLarge)
	}
}

func TestReadBodyStopsReadingAtTheLimit(t *testing.T) {
	// Arrange
	body := &zeros{}

	// Act
	_, err := readBody(body)

	// Assert
	if !errors.Is(err, errResponseTooLarge) {
		t.Errorf("err = %v, want %v", err, errResponseTooLarge)
	}
	if body.read > 2*maxResponseBody {
		t.Errorf("read %d bytes of an endless body, want it to stop near %d", body.read, maxResponseBody)
	}
}

// newGzipBombServer answers /feed with a gzip stream that unpacks to size
// zero bytes; it is written piece by piece, so the server never holds it.
func newGzipBombServer(t *testing.T, size int64, header http.Header) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/feed", func(w http.ResponseWriter, _ *http.Request) {
		for k, v := range header {
			w.Header()[k] = v
		}
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = io.Copy(zw, io.LimitReader(&zeros{}, size))
		_ = zw.Close()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchBodyRejectsAGzipBomb(t *testing.T) {
	// Arrange
	srv := newGzipBombServer(t, 8*maxResponseBody, nil)

	// Act
	body, err := fetchBody(context.Background(), srv.URL+"/feed", "*/*")

	// Assert
	if !errors.Is(err, errResponseTooLarge) || body != nil {
		t.Errorf("fetchBody = %d bytes, %v; want no bytes and %v", len(body), err, errResponseTooLarge)
	}
	if reason := BlockReason(err); reason != "" {
		t.Errorf("BlockReason = %q, want an ordinary source error, not an opt-out", reason)
	}
}

func TestFetchBodyRejectsAnOversizedCacheableResponse(t *testing.T) {
	// Arrange
	srv := newGzipBombServer(t, 2*maxResponseBody, http.Header{"Etag": {`"v1"`}})
	dir := t.TempDir()
	useCache(t, dir)

	// Act
	_, err := fetchBody(context.Background(), srv.URL+"/feed", "*/*")

	// Assert
	if !errors.Is(err, errResponseTooLarge) {
		t.Errorf("err = %v, want %v", err, errResponseTooLarge)
	}
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache entries = %v, want none", files)
	}
}

func TestSourcesRejectAnOversizedResponse(t *testing.T) {
	srv := newGzipBombServer(t, 2*maxResponseBody, nil)
	for _, typ := range []string{"rss", "json", "ical", "html"} {
		t.Run(typ, func(t *testing.T) {
			// Arrange
			cfg := stepConfig(t, `{"type": "`+typ+`", "url": "`+srv.URL+`/feed", "itemSelector": ".event"}`)

			// Act
			_, err := newTypedSource(cfg).Fetch(context.Background())

			// Assert
			if !errors.Is(err, errResponseTooLarge) {
				t.Errorf("err = %v, want %v", err, errResponseTooLarge)
			}
		})
	}
}
