package mapping

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// DecodeJSON parses data into a generic tree like json.Unmarshal into an
// interface{}, but keeps numbers as json.Number: as float64, an id such as
// 1234567 would come out of String as "1.234567e+06", and ids beyond 2^53
// would lose digits.
func DecodeJSON(data []byte) (interface{}, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid character after top-level value")
	}
	return v, nil
}

// MarshalNoEscape is json.Marshal without HTML escaping, for values that
// end up in hand-written source files: CSS selectors ("div > p") and
// regexes ("<b>") must stay readable instead of becoming \u003e / \u003c.
// Custom MarshalJSON methods must use it too, since json.Marshal's
// escaping is applied to their output separately.
func MarshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}
