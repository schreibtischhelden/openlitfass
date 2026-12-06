package app

import (
	"container/list"
	"net"
	"net/http"
	"sync"

	"golang.org/x/net/netutil"
)

// DefaultMaxConnections is the number of connections the public listener
// holds open at a time unless the instance sets another one (instance.json
// maxConnections, OL_MAX_CONNECTIONS). A connection that is sent a large
// data/events.json and does not read it costs up to about 300 KiB of socket
// buffers and memory; 256 of them fit into a container with 300 MiB next
// to a fetch run and a site build.
const DefaultMaxConnections = 256

// connLimiter caps the open connections of one listener. Without a cap a
// few thousand connections, idle or slow, are enough to get the process
// killed for its memory or to use up its file descriptors.
//
// At the cap, further clients wait in the kernel's accept queue. So that
// they do not wait for connections nobody uses - browsers keep theirs
// open for minutes - the last sixteenth of the slots is kept for new
// clients: while more than `soft` connections are open, the limiter closes
// the connection that has been idle the longest, and responses carry
// "Connection: close", so a connection is free again after its request.
// Clients open a new connection for their next request, as after any
// keep-alive timeout. Connections in the middle of a request are never
// closed.
type connLimiter struct {
	limit int
	soft  int // above this many open connections, room is made

	mu     sync.Mutex
	open   int
	idle   *list.List                 // net.Conn, longest idle first
	byConn map[net.Conn]*list.Element // idle connections
	closed map[net.Conn]bool          // closed here, the server has not noticed yet
	// closedIdle counts the idle connections closed to make room.
	closedIdle uint64
}

func newConnLimiter(limit int) *connLimiter {
	if limit < 1 {
		limit = DefaultMaxConnections
	}
	return &connLimiter{limit: limit, soft: limit - max(limit/16, 1), idle: list.New(), byConn: map[net.Conn]*list.Element{}, closed: map[net.Conn]bool{}}
}

// listener wraps ln so that Accept blocks while limit connections are
// open.
func (l *connLimiter) listener(ln net.Listener) net.Listener {
	return netutil.LimitListener(ln, l.limit)
}

// track is the http.Server.ConnState hook of the server on the limited
// listener.
func (l *connLimiter) track(c net.Conn, state http.ConnState) {
	l.mu.Lock()
	switch state {
	case http.StateNew:
		l.open++
	case http.StateActive:
		l.forget(c)
	case http.StateIdle:
		if !l.closed[c] {
			l.byConn[c] = l.idle.PushBack(c)
		}
	case http.StateHijacked, http.StateClosed:
		l.forget(c)
		if l.closed[c] {
			delete(l.closed, c) // already counted as gone
		} else {
			l.open--
		}
	}
	var victim net.Conn
	if l.open > l.soft {
		if oldest := l.idle.Front(); oldest != nil {
			victim, _ = oldest.Value.(net.Conn)
			l.forget(victim)
			l.closed[victim] = true
			l.open--
			l.closedIdle++
		}
	}
	l.mu.Unlock()
	if victim != nil {
		_ = victim.Close() // the server then reports it as StateClosed
	}
}

// handler wraps h: while the listener is crowded, every response asks the
// client to close the connection.
func (l *connLimiter) handler(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		crowded := l.open > l.soft
		l.mu.Unlock()
		if crowded {
			w.Header().Set("Connection", "close")
		}
		h.ServeHTTP(w, r)
	})
}

// forget takes c off the idle list. Callers hold l.mu.
func (l *connLimiter) forget(c net.Conn) {
	if el, ok := l.byConn[c]; ok {
		l.idle.Remove(el)
		delete(l.byConn, c)
	}
}

// stats returns the open connections and the idle ones closed so far.
func (l *connLimiter) stats() (open int, closedIdle uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.open, l.closedIdle
}
