// Package training ingests the training-range passes scored by the DCS MOOSE
// RANGE script.
//
// The DCS side sends one JSON envelope per bomb, rocket or gun pass over UDP
// (and, for tests, over the HTTP fallback). Ingestion is deliberately
// non-blocking: the socket reader only copies the datagram into a bounded
// queue, and a single worker validates, persists and announces it. A burst of
// rockets therefore never stalls DCS or the database.
package training

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"dcsmanager/internal/model"
)

// Store is the subset of the persistence layer ingestion needs.
type Store interface {
	SaveRangeSession(model.RangeSession) (model.RangeSession, error)
	SaveRangePass(sessionID int64, pass model.RangePass) (model.RangePass, error)
}

// Announcer receives accepted passes so a radio announcer can speak them. It
// must return immediately; the implementation owns its own queue.
type Announcer interface {
	Announce(session model.RangeSession, pass model.RangePass)
}

// Listener ingests range payloads from a UDP socket.
type Listener struct {
	store     Store
	announcer Announcer

	addr string
	conn *net.UDPConn

	queue chan []byte

	// listening is true while the read loop runs.
	listening atomic.Bool

	received      atomic.Uint64
	accepted      atomic.Uint64
	invalid       atomic.Uint64
	dropped       atomic.Uint64
	persistErrors atomic.Uint64
	lastPassAt    atomic.Int64

	mu        sync.Mutex
	lastError string

	// onPass, when set, is called after a pass is accepted (for SSE fan-out).
	onPass func(model.RangeSession, model.RangePass)
}

// Stats is the ingestion counter snapshot exposed by the API.
type Stats struct {
	Listening     bool   `json:"listening"`
	Addr          string `json:"addr,omitempty"`
	QueueDepth    int    `json:"queueDepth"`
	QueueCapacity int    `json:"queueCapacity"`
	Received      uint64 `json:"received"`
	Accepted      uint64 `json:"accepted"`
	Invalid       uint64 `json:"invalid"`
	Dropped       uint64 `json:"dropped"`
	PersistErrors uint64 `json:"persistErrors"`
	LastPassAt    int64  `json:"lastPassAt,omitempty"`
	LastError     string `json:"lastError,omitempty"`
}

// NewListener creates a listener writing to store. A nil store keeps validation
// and announcements working without persistence (useful in tests).
func NewListener(store Store) *Listener {
	return &Listener{
		store: store,
		queue: make(chan []byte, 512),
	}
}

// SetAnnouncer installs the optional radio announcer. A nil announcer disables
// announcements.
func (l *Listener) SetAnnouncer(a Announcer) { l.announcer = a }

// SetOnPass installs an optional callback invoked after each accepted pass. It
// must be cheap and non-blocking.
func (l *Listener) SetOnPass(fn func(model.RangeSession, model.RangePass)) { l.onPass = fn }

// Listen opens the UDP socket bound to addr.
func Listen(addr string) (*net.UDPConn, error) {
	udpAddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	return net.ListenUDP("udp", udpAddr)
}

// Serve reads datagrams until ctx is cancelled or the socket is closed. The
// read loop never blocks on persistence: it hands each datagram to the worker
// through a bounded queue and drops it (with a counter) when the queue is full.
//
// Serve is meant to run in its own goroutine.
func (l *Listener) Serve(ctx context.Context, conn *net.UDPConn) {
	l.conn = conn
	l.addr = conn.LocalAddr().String()
	l.listening.Store(true)
	defer l.listening.Store(false)

	workerCtx, workerCancel := context.WithCancel(ctx)
	var worker sync.WaitGroup
	worker.Add(1)
	go func() {
		defer worker.Done()
		l.worker(workerCtx)
	}()

	// Closing the socket is what unblocks ReadFromUDP cleanly when the context
	// ends. The caller may close it again; a double close only returns an error.
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	buf := make([]byte, 64<<10)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			l.setLastError(err)
			log.Printf("range: udp read: %v", err)
			continue
		}
		l.received.Add(1)
		payload := make([]byte, n)
		copy(payload, buf[:n])
		select {
		case l.queue <- payload:
		default:
			l.dropped.Add(1)
			if n := l.dropped.Load(); n == 1 || n%100 == 0 {
				log.Printf("range: queue full, dropped %d payload(s)", n)
			}
		}
	}
	// Closing the socket is enough to end the read loop; stop the worker too so
	// Serve never hangs when the caller only closed the connection.
	workerCancel()
	worker.Wait()
}

func (l *Listener) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case payload := <-l.queue:
			if _, _, err := l.Ingest(payload); err != nil {
				l.setLastError(err)
				log.Printf("range: rejected payload: %v", err)
			}
		}
	}
}

// Ingest decodes, validates and persists one payload. It is synchronous and is
// shared by the UDP worker and the HTTP fallback endpoint.
func (l *Listener) Ingest(payload []byte) (model.RangeSession, model.RangePass, error) {
	var env Envelope
	if err := json.Unmarshal(payload, &env); err != nil {
		l.invalid.Add(1)
		return model.RangeSession{}, model.RangePass{}, err
	}
	if err := NormalizeEnvelope(&env, time.Now()); err != nil {
		l.invalid.Add(1)
		return model.RangeSession{}, model.RangePass{}, err
	}

	session := env.ToSession()
	pass := env.ToPass(0)
	if l.store != nil {
		saved, err := l.store.SaveRangeSession(session)
		if err != nil {
			l.persistErrors.Add(1)
			return model.RangeSession{}, model.RangePass{}, err
		}
		session = saved
		savedPass, err := l.store.SaveRangePass(saved.ID, pass)
		if err != nil {
			l.persistErrors.Add(1)
			return model.RangeSession{}, model.RangePass{}, err
		}
		pass = savedPass
	}

	l.accepted.Add(1)
	l.lastPassAt.Store(time.Now().UnixMilli())
	l.clearLastError()
	if l.announcer != nil {
		l.announcer.Announce(session, pass)
	}
	if l.onPass != nil {
		l.onPass(session, pass)
	}
	return session, pass, nil
}

// Stats returns a consistent snapshot of the counters.
func (l *Listener) Stats() Stats {
	l.mu.Lock()
	lastErr := l.lastError
	l.mu.Unlock()
	return Stats{
		Listening:     l.listening.Load(),
		Addr:          l.addr,
		QueueDepth:    len(l.queue),
		QueueCapacity: cap(l.queue),
		Received:      l.received.Load(),
		Accepted:      l.accepted.Load(),
		Invalid:       l.invalid.Load(),
		Dropped:       l.dropped.Load(),
		PersistErrors: l.persistErrors.Load(),
		LastPassAt:    l.lastPassAt.Load(),
		LastError:     lastErr,
	}
}

func (l *Listener) setLastError(err error) {
	if err == nil {
		return
	}
	l.mu.Lock()
	l.lastError = err.Error()
	l.mu.Unlock()
}

func (l *Listener) clearLastError() {
	l.mu.Lock()
	if l.lastError != "" {
		l.lastError = ""
	}
	l.mu.Unlock()
}
