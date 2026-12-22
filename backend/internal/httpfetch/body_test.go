package httpfetch

import (
	"errors"
	"io"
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
	t.Parallel()
	// Arrange
	body := io.LimitReader(&zeros{}, MaxResponseBody)

	// Act
	got, err := ReadBody(body)

	// Assert
	if err != nil || len(got) != MaxResponseBody {
		t.Errorf("ReadBody = %d bytes, %v; want %d bytes and no error", len(got), err, MaxResponseBody)
	}
}

func TestReadBodyRejectsABodyAboveTheLimit(t *testing.T) {
	t.Parallel()
	// Arrange
	body := io.LimitReader(&zeros{}, MaxResponseBody+1)

	// Act
	got, err := ReadBody(body)

	// Assert
	if !errors.Is(err, ErrResponseTooLarge) || got != nil {
		t.Errorf("ReadBody = %d bytes, %v; want no bytes and %v", len(got), err, ErrResponseTooLarge)
	}
}

func TestReadBodyStopsReadingAtTheLimit(t *testing.T) {
	t.Parallel()
	// Arrange
	body := &zeros{}

	// Act
	_, err := ReadBody(body)

	// Assert
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Errorf("err = %v, want %v", err, ErrResponseTooLarge)
	}
	if body.read > 2*MaxResponseBody {
		t.Errorf("read %d bytes of an endless body, want it to stop near %d", body.read, MaxResponseBody)
	}
}
