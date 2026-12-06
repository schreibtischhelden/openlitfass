package sources

import (
	"errors"
	"io"
)

// maxResponseBody is the largest response body a source may answer with.
// It counts the bytes after Content-Encoding is undone, so a small
// compressed response that unpacks to gigabytes stops here as well.
const maxResponseBody = 16 << 20

var errResponseTooLarge = errors.New("response larger than 16 MiB")

// readBody reads a response body into memory, up to maxResponseBody. A
// larger body is an error of the source like any other: nothing of it is
// parsed and the rest is not read.
func readBody(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxResponseBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxResponseBody {
		return nil, errResponseTooLarge
	}
	return body, nil
}
