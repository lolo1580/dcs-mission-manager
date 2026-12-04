package landing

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

type Store interface {
	// SaveLanding reports whether the row was inserted; a repeated UID returns
	// the stored row with created=false so callers can skip side effects.
	SaveLanding(model.Landing) (model.Landing, bool, error)
}

type Listener struct {
	store Store
	queue chan []byte

	listening  atomic.Bool
	received   atomic.Uint64
	accepted   atomic.Uint64
	invalid    atomic.Uint64
	dropped    atomic.Uint64
	persisted  atomic.Uint64
	duplicates atomic.Uint64

	mu        sync.Mutex
	addr      string
	lastError string
	lastAt    atomic.Int64

	onLanding func(model.Landing)
}

type Stats struct {
	Listening  bool   `json:"listening"`
	Addr       string `json:"addr,omitempty"`
	QueueDepth int    `json:"queueDepth"`
	QueueSize  int    `json:"queueCapacity"`
	Received   uint64 `json:"received"`
	Accepted   uint64 `json:"accepted"`
	Invalid    uint64 `json:"invalid"`
	Dropped    uint64 `json:"dropped"`
	Persisted  uint64 `json:"persisted"`
	Duplicates uint64 `json:"duplicates"`
	LastAt     int64  `json:"lastAt,omitempty"`
	LastError  string `json:"lastError,omitempty"`
}

func NewListener(store Store) *Listener {
	return &Listener{store: store, queue: make(chan []byte, 256)}
}

func (l *Listener) SetOnLanding(fn func(model.Landing)) {
	l.mu.Lock()
	l.onLanding = fn
	l.mu.Unlock()
}

func Listen(addr string) (*net.UDPConn, error) {
	udpAddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	return net.ListenUDP("udp", udpAddr)
}

func (l *Listener) Serve(ctx context.Context, conn *net.UDPConn) {
	l.mu.Lock()
	l.addr = conn.LocalAddr().String()
	l.mu.Unlock()
	l.listening.Store(true)
	defer l.listening.Store(false)

	workerCtx, cancel := context.WithCancel(ctx)
	var worker sync.WaitGroup
	worker.Add(1)
	go func() {
		defer worker.Done()
		l.worker(workerCtx)
	}()
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	buf := make([]byte, 32<<10)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			l.setError(err)
			log.Printf("landing: udp read: %v", err)
			continue
		}
		l.received.Add(1)
		payload := make([]byte, n)
		copy(payload, buf[:n])
		select {
		case l.queue <- payload:
		default:
			l.dropped.Add(1)
		}
	}
	cancel()
	worker.Wait()
}

func (l *Listener) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case payload := <-l.queue:
			if _, err := l.Ingest(payload); err != nil {
				l.setError(err)
				log.Printf("landing: rejected payload: %v", err)
			}
		}
	}
}

func (l *Listener) Ingest(payload []byte) (model.Landing, error) {
	var env Envelope
	if err := json.Unmarshal(payload, &env); err != nil {
		l.invalid.Add(1)
		return model.Landing{}, err
	}
	if err := Normalize(&env, time.Now()); err != nil {
		l.invalid.Add(1)
		return model.Landing{}, err
	}
	item := env.ToLanding(0)
	if l.store != nil {
		saved, created, err := l.store.SaveLanding(item)
		if err != nil {
			return model.Landing{}, err
		}
		item = saved
		if !created {
			// A retransmitted datagram must not trigger a second radio call.
			l.duplicates.Add(1)
			l.clearError()
			return item, nil
		}
		l.persisted.Add(1)
	}
	l.accepted.Add(1)
	l.lastAt.Store(time.Now().UnixMilli())
	l.clearError()
	l.mu.Lock()
	onLanding := l.onLanding
	l.mu.Unlock()
	if onLanding != nil {
		onLanding(item)
	}
	return item, nil
}

func (l *Listener) Stats() Stats {
	l.mu.Lock()
	addr, lastErr := l.addr, l.lastError
	l.mu.Unlock()
	return Stats{
		Listening:  l.listening.Load(),
		Addr:       addr,
		QueueDepth: len(l.queue),
		QueueSize:  cap(l.queue),
		Received:   l.received.Load(),
		Accepted:   l.accepted.Load(),
		Invalid:    l.invalid.Load(),
		Dropped:    l.dropped.Load(),
		Persisted:  l.persisted.Load(),
		Duplicates: l.duplicates.Load(),
		LastAt:     l.lastAt.Load(),
		LastError:  lastErr,
	}
}

func (l *Listener) setError(err error) {
	if err == nil {
		return
	}
	l.mu.Lock()
	l.lastError = err.Error()
	l.mu.Unlock()
}

func (l *Listener) clearError() {
	l.mu.Lock()
	l.lastError = ""
	l.mu.Unlock()
}
