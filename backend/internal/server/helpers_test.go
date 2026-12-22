package server

import (
	"bytes"
	"log/slog"
	"net"
	"sync"
	"testing"

	"openlitfass/backend/internal/logging"
)

// captureLog returns a logger that writes into the returned buffer, in the
// text format.
func captureLog() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return logging.New(&buf, logging.FormatText, logging.LevelDebug), &buf
}

// pipeListener is an in-memory listener: its connections are net.Pipe
// pairs, which testing/synctest can wait for and whose deadlines follow the
// bubble's clock, unlike real sockets.
type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }

// dial returns the client end of a new connection.
func (l *pipeListener) dial(t *testing.T) net.Conn {
	t.Helper()
	client, server := net.Pipe()
	select {
	case l.conns <- server:
	case <-l.done:
		t.Fatal("dial on a closed listener")
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "pipe" }
