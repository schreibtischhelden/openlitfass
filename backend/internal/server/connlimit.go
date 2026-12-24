package server

import (
	"container/list"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
)

// minIdleBeforeClose is how long a keep-alive connection must have been
// idle before the limiter closes it to make room. A client that sends its
// next request right away would otherwise send it into a connection the
// server is closing, and lose it; such clients are asked to close their
// connection with their next response instead.
const minIdleBeforeClose = time.Second

// refusalLogEvery is the least time between two log lines about
// connections turned away for perClient. The metric counts every one, but
// many operators only read the log, and an instance behind a CDN that
// needs maxConnectionsPerClient 0 shows up here first.
const refusalLogEvery = time.Minute

// connLimiter caps the open connections of one listener. Without a cap a
// few thousand connections, idle or slow, are enough to get the process
// killed for its memory or to use up its file descriptors.
//
// At the cap, further clients wait in the kernel's accept queue. So that
// they do not wait for connections nobody uses - browsers keep theirs
// open for minutes - the last sixteenth of the slots is kept for new
// clients: while more than `soft` connections are open ("crowded"), the
// limiter closes the connection that has been idle the longest (once it has
// been idle for minIdle), and responses carry "Connection: close", so a
// connection is free again after its request. Clients open a new
// connection for their next request, as after any keep-alive timeout.
// Connections in the middle of a request are never closed.
//
// So that one client cannot take the slots kept for others and leave
// everyone else in the accept queue, a public address that already holds
// perClient connections gets no further one while the listener is crowded:
// the connection is accepted and closed at once with a 503 instead of
// waiting unseen. Loopback, private and link-local addresses are exempt -
// behind a reverse proxy every visitor has the proxy's address.
type connLimiter struct {
	limit     int
	soft      int // above this many open connections, room is made
	perClient int // 0: no limit per address
	minIdle   time.Duration
	// exempt reports the addresses perClient does not apply to.
	exempt func(netip.Addr) bool
	// logIP is how logRefusal names the client (settings.LogClientIP*);
	// empty means truncated.
	logIP string
	// refusal is the answer to a connection over perClient (refusalWith).
	refusal []byte
	// log receives logRefusal's lines; nil: not logged.
	log *slog.Logger

	mu       sync.Mutex
	open     int
	idle     *list.List                 // idleConn, longest idle first
	byConn   map[net.Conn]*list.Element // idle connections
	closed   map[net.Conn]bool          // closed here, the server has not noticed yet
	byClient map[netip.Addr]int         // accepted connections per address, until closed
	timer    *time.Timer                // pending makeRoom for a connection not idle long enough
	// closedIdle counts the idle connections closed to make room, refused
	// the connections turned away for perClient.
	closedIdle uint64
	refused    uint64
	// refusals since the last log line about them, and when that was.
	unlogged uint64
	loggedAt time.Time
	// changed holds a token whenever the counts above may have changed since
	// it was last drained, so that tests wait for an event instead of polling.
	changed chan struct{}
}

type idleConn struct {
	c     net.Conn
	since time.Time
}

func newConnLimiter(limit, perClient int) *connLimiter {
	if limit < 1 {
		limit = settings.DefaultMaxConnections
	}
	return &connLimiter{
		limit: limit, soft: limit - max(limit/16, 1), perClient: max(perClient, 0),
		minIdle: minIdleBeforeClose, exempt: notPublic, refusal: refusalWith(http.StatusText(http.StatusServiceUnavailable)),
		idle: list.New(), byConn: map[net.Conn]*list.Element{}, closed: map[net.Conn]bool{}, byClient: map[netip.Addr]int{},
		changed: make(chan struct{}, 1),
	}
}

// notPublic reports addresses that are not on the public internet:
// reverse proxies, container networks and the machine itself.
func notPublic(a netip.Addr) bool {
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsUnspecified()
}

// listener wraps ln so that Accept blocks while limit connections are
// open and turns away connections of addresses over perClient.
func (l *connLimiter) listener(ln net.Listener) net.Listener {
	return &limitListener{Listener: ln, l: l, sem: make(chan struct{}, l.limit), done: make(chan struct{})}
}

type limitListener struct {
	net.Listener
	l         *connLimiter
	sem       chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func (ln *limitListener) Accept() (net.Conn, error) {
	for {
		select {
		case ln.sem <- struct{}{}:
		case <-ln.done:
			return nil, net.ErrClosed
		}
		c, err := ln.Listener.Accept()
		if err != nil {
			<-ln.sem
			return nil, err
		}
		addr, counted, ok := ln.l.admit(c)
		if !ok {
			refuse(c, ln.l.refusal)
			ln.l.logRefusal(addr)
			<-ln.sem
			continue
		}
		return &limitConn{Conn: c, release: func() {
			if counted {
				ln.l.release(addr)
			}
			<-ln.sem
		}}, nil
	}
}

func (ln *limitListener) Close() error {
	ln.closeOnce.Do(func() { close(ln.done) })
	return ln.Listener.Close()
}

// refusalWith is the whole answer to a connection over perClient, with text as
// its body. It is sent before the request is read; the socket buffer of a new
// connection takes it at once.
func refusalWith(text string) []byte {
	text += "\n"
	return []byte("HTTP/1.1 503 Service Unavailable\r\n" +
		"Retry-After: 5\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Length: " + strconv.Itoa(len(text)) + "\r\n" +
		"Connection: close\r\n\r\n" + text)
}

func refuse(c net.Conn, answer []byte) {
	_ = c.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = c.Write(answer)
	_ = c.Close()
}

// limitConn gives its slot back when it is closed.
type limitConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

// admit decides whether c may take a slot (ok) and, if its address is
// subject to perClient, counts it for that address (counted).
func (l *connLimiter) admit(c net.Conn) (addr netip.Addr, counted, ok bool) {
	if l.perClient == 0 {
		return netip.Addr{}, false, true
	}
	ap, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil {
		return netip.Addr{}, false, true
	}
	addr = ap.Addr().Unmap()
	if l.exempt(addr) {
		return netip.Addr{}, false, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open+1 > l.soft && l.byClient[addr] >= l.perClient {
		l.refused++
		l.unlogged++
		l.notify()
		return addr, false, false
	}
	l.byClient[addr]++
	return addr, true, true
}

// logRefusal writes a log line about connections turned away for
// perClient, at most once per refusalLogEvery. Only public addresses are
// ever turned away, so addr is one of those.
func (l *connLimiter) logRefusal(addr netip.Addr) {
	l.mu.Lock()
	now := time.Now()
	if !l.loggedAt.IsZero() && now.Sub(l.loggedAt) < refusalLogEvery {
		l.mu.Unlock()
		return
	}
	n := l.unlogged
	l.unlogged, l.loggedAt = 0, now
	l.mu.Unlock()
	attrs := []any{slog.Uint64("refused", n), slog.Int("max_connections_per_client", l.perClient)}
	if c := clientForLog(addr, l.logIP); c != "" {
		attrs = append(attrs, slog.String("latest_client", c))
	}
	logging.OrDiscard(l.log).Warn("connection limit: connections turned away with 503 since the last report, their address already held maxConnectionsPerClient connections while the site's port was crowded; behind Cloudflare, another CDN or a proxy with a public address, set maxConnectionsPerClient to 0", attrs...)
}

// clientForLog names addr for the log as mode says: the whole address, the
// network around it (IPv4 /24, IPv6 /48) or, with settings.LogClientIPOff,
// nothing. An unknown mode counts as truncated.
func clientForLog(addr netip.Addr, mode string) string {
	addr = addr.Unmap()
	switch mode {
	case settings.LogClientIPOff:
		return ""
	case settings.LogClientIPFull:
		return addr.String()
	}
	bits := 48
	if addr.Is4() {
		bits = 24
	}
	p, err := addr.Prefix(bits)
	if err != nil {
		return ""
	}
	return p.String()
}

// release uncounts a closed connection of addr.
func (l *connLimiter) release(addr netip.Addr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byClient[addr]--; l.byClient[addr] <= 0 {
		delete(l.byClient, addr)
	}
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
			l.byConn[c] = l.idle.PushBack(idleConn{c: c, since: time.Now()})
		}
	case http.StateHijacked, http.StateClosed:
		l.forget(c)
		if l.closed[c] {
			delete(l.closed, c) // already counted as gone
		} else {
			l.open--
		}
	}
	victim := l.makeRoom(time.Now())
	l.notify()
	l.mu.Unlock()
	if victim != nil {
		_ = victim.Close() // the server then reports it as StateClosed
	}
}

// makeRoom picks the idle connection to close while the listener is
// crowded and counts it as gone; the caller closes it outside l.mu. If the
// longest idle connection has not been idle for minIdle yet, it tries
// again when it has. Callers hold l.mu.
func (l *connLimiter) makeRoom(now time.Time) net.Conn {
	if l.open <= l.soft {
		return nil
	}
	oldest := l.idle.Front()
	if oldest == nil {
		return nil
	}
	ic, _ := oldest.Value.(idleConn)
	if wait := l.minIdle - now.Sub(ic.since); wait > 0 {
		if l.timer == nil {
			l.timer = time.AfterFunc(wait, l.retryMakeRoom)
		}
		return nil
	}
	l.forget(ic.c)
	l.closed[ic.c] = true
	l.open--
	l.closedIdle++
	return ic.c
}

func (l *connLimiter) retryMakeRoom() {
	l.mu.Lock()
	l.timer = nil
	victim := l.makeRoom(time.Now())
	l.notify()
	l.mu.Unlock()
	if victim != nil {
		_ = victim.Close()
	}
}

// crowded reports whether more than soft connections are open.
func (l *connLimiter) crowded() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.open > l.soft
}

// handler wraps h: while the listener is crowded, every response asks the
// client to close the connection.
func (l *connLimiter) handler(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.crowded() {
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

// stats returns the open connections, the idle ones closed so far and the
// ones refused for perClient.
func (l *connLimiter) stats() (open int, closedIdle, refused uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.open, l.closedIdle, l.refused
}

// notify records that the counts may have changed. Callers hold l.mu.
func (l *connLimiter) notify() {
	select {
	case l.changed <- struct{}{}:
	default:
	}
}
