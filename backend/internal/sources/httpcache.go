package sources

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The HTTP cache keeps the last 200 response of every GET request that
// carried a validator (ETag or Last-Modified) on disk, under
// <instance>/cache/http/. The next run sends If-None-Match /
// If-Modified-Since; a 304 is answered with the stored body as a 200, so
// parsers and multi-step sources see no difference.
//
// It sits below the robots.txt check in politeTransport: a request that a
// publisher's opt-out stops never reaches the cache, so a blocked source
// is never served from it. The opt-outs a response carries (optout.go)
// are checked on what the cache returns, so a 304's new headers count, and
// a blocked response is removed from the cache again.

const (
	// cacheMaxBody is the largest response body that is stored. It equals
	// maxResponseBody: a larger response passes through uncached and the
	// source reading it fails on that limit (readBody).
	cacheMaxBody = maxResponseBody
	// cacheMaxMeta bounds the metadata line of an entry file.
	cacheMaxMeta = 64 << 10
	cacheMagic   = "openlitfass-http-cache 1\n"
	cacheExt     = ".entry"
	cacheTmp     = ".tmp-"
)

// HTTPCache is the on-disk response cache of one fetch run. Entries the
// run did not use are removed by Prune, so the cache only ever holds the
// URLs the instance currently fetches.
type HTTPCache struct {
	dir string

	mu   sync.Mutex
	used map[string]bool
}

// OpenHTTPCache creates dir if needed and returns a cache stored there.
func OpenHTTPCache(dir string) (*HTTPCache, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("http cache: %w", err)
	}
	return &HTTPCache{dir: dir, used: map[string]bool{}}, nil
}

var currentHTTPCache atomic.Pointer[HTTPCache]

// SetHTTPCache makes every source request use c; nil switches the cache
// off.
func SetHTTPCache(c *HTTPCache) { currentHTTPCache.Store(c) }

// Prune removes every entry the requests since OpenHTTPCache did not use,
// and temporary files left by an interrupted write. Call it only after a
// run in which every source was tried, or entries of sources that did not
// get their turn would be lost.
func (c *HTTPCache) Prune() (removed int, err error) {
	names, err := os.ReadDir(c.dir)
	if err != nil {
		return 0, fmt.Errorf("http cache: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var errs []error
	for _, e := range names {
		name := e.Name()
		key, isEntry := strings.CutSuffix(name, cacheExt)
		if (isEntry && c.used[key]) || (!isEntry && !strings.HasPrefix(name, cacheTmp)) {
			continue
		}
		if err := os.Remove(filepath.Join(c.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}

// cacheMeta is the first line of an entry file; the body follows.
type cacheMeta struct {
	URL    string      `json:"url"`
	Accept string      `json:"accept,omitempty"`
	Header http.Header `json:"header"`
	Size   int         `json:"size"`
	SHA256 string      `json:"sha256"`
	Stored time.Time   `json:"stored"`
}

type cacheEntry struct {
	meta cacheMeta
	body []byte
}

func (e *cacheEntry) etag() string         { return e.meta.Header.Get("ETag") }
func (e *cacheEntry) lastModified() string { return e.meta.Header.Get("Last-Modified") }

// cacheKey names the entry of a request: its URL and the Accept header
// (a server may answer the same URL differently per Accept).
func cacheKey(req *http.Request) string {
	sum := sha256.Sum256([]byte(req.URL.String() + "\n" + req.Header.Get("Accept")))
	return hex.EncodeToString(sum[:])
}

func (c *HTTPCache) path(key string) string { return filepath.Join(c.dir, key+cacheExt) }

func (c *HTTPCache) markUsed(key string) {
	c.mu.Lock()
	c.used[key] = true
	c.mu.Unlock()
}

// load returns the entry for key, or nil if there is none. A damaged
// entry (truncated, wrong checksum, other URL) is removed and treated as
// missing, so the request is simply made in full.
func (c *HTTPCache) load(key string, req *http.Request) *cacheEntry {
	f, err := os.Open(c.path(key))
	if err != nil {
		return nil
	}
	defer f.Close()
	e, err := readEntry(f)
	if err == nil && (e.meta.URL != req.URL.String() || e.meta.Accept != req.Header.Get("Accept")) {
		err = errors.New("entry belongs to another request")
	}
	if err != nil {
		log.Printf("http cache: discarding entry for %q: %v", req.URL.Redacted(), err) //nolint:gosec // %q escapes control characters
		c.remove(key)
		return nil
	}
	return e
}

func readEntry(r io.Reader) (*cacheEntry, error) {
	br := bufio.NewReader(io.LimitReader(r, int64(len(cacheMagic))+cacheMaxMeta+cacheMaxBody+1))
	magic := make([]byte, len(cacheMagic))
	if _, err := io.ReadFull(br, magic); err != nil || string(magic) != cacheMagic {
		return nil, errors.New("not a cache entry")
	}
	line, err := br.ReadSlice('\n')
	if err != nil {
		return nil, fmt.Errorf("metadata: %w", err)
	}
	var e cacheEntry
	if err := json.Unmarshal(line, &e.meta); err != nil {
		return nil, fmt.Errorf("metadata: %w", err)
	}
	if e.body, err = io.ReadAll(br); err != nil {
		return nil, fmt.Errorf("body: %w", err)
	}
	sum := sha256.Sum256(e.body)
	if len(e.body) != e.meta.Size || hex.EncodeToString(sum[:]) != e.meta.SHA256 {
		return nil, errors.New("body does not match its checksum")
	}
	return &e, nil
}

// store writes the entry atomically: to a temporary file first, renamed
// over the old entry, so a crash leaves either the old or the new one.
func (c *HTTPCache) store(key string, e *cacheEntry) error {
	sum := sha256.Sum256(e.body)
	e.meta.Size = len(e.body)
	e.meta.SHA256 = hex.EncodeToString(sum[:])
	meta, err := json.Marshal(e.meta)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.dir, cacheTmp+"*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(cacheMagic)
	if err == nil {
		_, err = tmp.Write(append(meta, '\n'))
	}
	if err == nil {
		_, err = tmp.Write(e.body)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), c.path(key))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

func (c *HTTPCache) remove(key string) {
	if err := os.Remove(c.path(key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("http cache: %v", err)
	}
}

// withHTTPCache puts the cache between t's checks and the network. The
// robots.txt requests keep their own, uncached transport.
func withHTTPCache(t *politeTransport) *politeTransport {
	t.base = cachingTransport{base: t.base}
	return t
}

// cachingTransport answers requests from the current HTTPCache where the
// server confirms (304) that the stored body is still valid.
type cachingTransport struct {
	base http.RoundTripper
}

func (t cachingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c := currentHTTPCache.Load()
	if c == nil || !cacheable(req) {
		return t.base.RoundTrip(req)
	}
	key := cacheKey(req)
	c.markUsed(key)
	entry := c.load(key, req)
	if entry != nil {
		req = req.Clone(req.Context())
		if v := entry.etag(); v != "" {
			req.Header.Set("If-None-Match", v)
		}
		if v := entry.lastModified(); v != "" {
			req.Header.Set("If-Modified-Since", v)
		}
	}

	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusNotModified && entry != nil:
		return c.revalidated(key, entry, resp), nil
	case resp.StatusCode == http.StatusOK:
		return c.fresh(key, req, resp)
	}
	return resp, nil
}

// cacheable is true for requests whose response may be stored: plain GETs
// without credentials, ranges or validators of the caller's own.
func cacheable(req *http.Request) bool {
	if req.Method != http.MethodGet || hasNoStore(req.Header) {
		return false
	}
	for _, h := range []string{"Authorization", "Cookie", "Range", "If-None-Match", "If-Modified-Since"} {
		if req.Header.Get(h) != "" {
			return false
		}
	}
	return req.URL.Scheme == "http" || req.URL.Scheme == "https"
}

func hasNoStore(h http.Header) bool {
	for _, v := range h.Values("Cache-Control") {
		for _, d := range strings.Split(v, ",") {
			name, _, _ := strings.Cut(strings.TrimSpace(d), "=")
			if strings.EqualFold(name, "no-store") {
				return true
			}
		}
	}
	return false
}

// revalidated turns a 304 into a 200 with the stored body. Headers of the
// 304 replace the stored ones (RFC 9111 section 4.3.4); the entry is
// rewritten only if its validators changed.
func (c *HTTPCache) revalidated(key string, entry *cacheEntry, resp *http.Response) *http.Response {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	_ = resp.Body.Close()

	oldETag, oldLM := entry.etag(), entry.lastModified()
	header := entry.meta.Header.Clone()
	if header == nil {
		header = http.Header{}
	}
	for k, v := range storableHeader(resp.Header) {
		header[k] = v
	}
	entry.meta.Header = header
	if entry.etag() != oldETag || entry.lastModified() != oldLM {
		if err := c.store(key, entry); err != nil {
			log.Printf("http cache: %q: %v", resp.Request.URL.Redacted(), err)
		}
	}
	countCacheHit(resp.Request.Context())

	out := *resp
	out.Status = "200 OK"
	out.StatusCode = http.StatusOK
	out.Header = header.Clone()
	out.Header.Set("Content-Length", strconv.Itoa(len(entry.body)))
	out.ContentLength = int64(len(entry.body))
	out.Body = io.NopCloser(bytes.NewReader(entry.body))
	return &out
}

// fresh stores a 200 response that carries a validator and may be stored,
// and hands it on with its body read into memory.
func (c *HTTPCache) fresh(key string, req *http.Request, resp *http.Response) (*http.Response, error) {
	header := storableHeader(resp.Header)
	if hasNoStore(resp.Header) || (header.Get("ETag") == "" && header.Get("Last-Modified") == "") {
		c.remove(key)
		return resp, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, cacheMaxBody+1))
	if err != nil {
		_ = resp.Body.Close()
		return nil, err
	}
	if len(body) > cacheMaxBody {
		c.remove(key)
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
		return resp, nil
	}
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))

	entry := &cacheEntry{body: body, meta: cacheMeta{
		URL:    req.URL.String(),
		Accept: req.Header.Get("Accept"),
		Header: header,
		Stored: time.Now().UTC(),
	}}
	if err := c.store(key, entry); err != nil {
		log.Printf("http cache: %q: %v", req.URL.Redacted(), err) //nolint:gosec // %q escapes control characters
	}
	return resp, nil
}

// storableHeader drops what must not be replayed: hop-by-hop fields,
// cookies and the length (the body is read anew).
func storableHeader(h http.Header) http.Header {
	out := h.Clone()
	for _, k := range []string{"Connection", "Keep-Alive", "Proxy-Connection", "Transfer-Encoding", "Upgrade", "Trailer", "Set-Cookie", "Content-Length", "Date", "Age"} {
		out.Del(k)
	}
	return out
}

// FetchStats counts what the HTTP cache did for the requests made with a
// context from WithFetchStats.
type FetchStats struct {
	cacheHits atomic.Int64
}

// CacheHits is the number of responses served from the HTTP cache after
// the server answered 304 Not Modified.
func (s *FetchStats) CacheHits() int { return int(s.cacheHits.Load()) }

type fetchStatsKey struct{}

// WithFetchStats returns a context whose requests are counted in the
// returned FetchStats.
func WithFetchStats(ctx context.Context) (context.Context, *FetchStats) {
	s := &FetchStats{}
	return context.WithValue(ctx, fetchStatsKey{}, s), s
}

func countCacheHit(ctx context.Context) {
	if s, ok := ctx.Value(fetchStatsKey{}).(*FetchStats); ok {
		s.cacheHits.Add(1)
	}
}
