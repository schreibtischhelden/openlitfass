package httpfetch

import (
	"errors"
	"io"
)

// MaxResponseBody is the largest response body a source may answer with.
// It counts the bytes after Content-Encoding is undone, so a small
// compressed response that unpacks to gigabytes stops here as well.
const MaxResponseBody = 16 << 20

// ErrResponseTooLarge is the error of ReadBody for a body above
// MaxResponseBody.
var ErrResponseTooLarge = errors.New("response larger than 16 MiB")

// ReadBody reads a response body into memory, up to MaxResponseBody. A
// larger body is an error of the source like any other: nothing of it is
// parsed and the rest is not read.
func ReadBody(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, MaxResponseBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxResponseBody {
		return nil, ErrResponseTooLarge
	}
	return body, nil
}
