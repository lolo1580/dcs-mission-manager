// Package exporter ingests the passes produced by the DCS-side exporter, the
// native tracker that replaces MOOSE RANGE for missions that do not load it.
//
// The DCS exporter cannot open a socket from the mission state, so the hook
// drains its queue and sends one JSON batch per datagram to a dedicated UDP
// port (5007 by default). This package validates the batch with the same rules
// as the MOOSE range path, links it to the running mission and stores it in the
// existing range tables.
package exporter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dcsmanager/internal/model"
	"dcsmanager/internal/training"
)

// Version is the wire protocol version. A batch with another version is
// rejected rather than guessed at.
const Version = 1

// MaxPasses bounds one datagram. The hook already splits its queue; this is the
// server-side guard.
const MaxPasses = 200

// Message is one exporter datagram.
type Message struct {
	Type    string                  `json:"type"`
	Version int                     `json:"version"`
	Source  string                  `json:"source,omitempty"`
	Session training.SessionPayload `json:"session"`
	Passes  []Pass                  `json:"passes"`
	EndedAt int64                   `json:"endedAt,omitempty"`
}

// Pass is a range pass plus the measurements the native tracker provides and
// MOOSE does not: bank at release and target health before/after the pass.
type Pass struct {
	training.PassPayload
	RollDeg           float64 `json:"rollDeg,omitempty"`
	TargetHealthStart float64 `json:"targetHealthStart,omitempty"`
	TargetHealthEnd   float64 `json:"targetHealthEnd,omitempty"`
}

// Store is the subset of the database the exporter writes to.
type Store interface {
	SaveRangeSession(model.RangeSession) (model.RangeSession, error)
	SaveRangePass(sessionID int64, pass model.RangePass) (model.RangePass, error)
	OpenMissionID() int64
}

// Stats reports what the listener has seen, for the status endpoint and logs.
type Stats struct {
	Received  uint64 `json:"received"`
	Accepted  uint64 `json:"accepted"`
	Invalid   uint64 `json:"invalid"`
	Dropped   uint64 `json:"dropped"`
	LastError string `json:"lastError,omitempty"`
}

// Listener receives exporter datagrams and persists their passes.
type Listener struct {
	store Store

	queue chan []byte

	received atomic.Uint64
	accepted atomic.Uint64
	invalid  atomic.Uint64
	dropped  atomic.Uint64

	mu        sync.Mutex
	lastError string
}

// NewListener creates a listener writing to store.
func NewListener(store Store) *Listener {
	return &Listener{
		store: store,
		queue: make(chan []byte, 256),
	}
}

// Stats returns a snapshot of the counters.
func (l *Listener) Stats() Stats {
	l.mu.Lock()
	last := l.lastError
	l.mu.Unlock()
	return Stats{
		Received:  l.received.Load(),
		Accepted:  l.accepted.Load(),
		Invalid:   l.invalid.Load(),
		Dropped:   l.dropped.Load(),
		LastError: last,
	}
}

func (l *Listener) setLastError(err error) {
	l.mu.Lock()
	l.lastError = err.Error()
	l.mu.Unlock()
}

// Ingest validates one datagram and stores every pass. It returns the number of
// passes accepted. A malformed batch is rejected whole: a partial write would
// show a range that never happened.
func (l *Listener) Ingest(payload []byte) (int, error) {
	l.received.Add(1)
	var msg Message
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&msg); err != nil {
		l.invalid.Add(1)
		l.setLastError(err)
		return 0, fmt.Errorf("decode: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(msg.Type), "exporter") {
		l.invalid.Add(1)
		return 0, fmt.Errorf("unexpected payload type %q", msg.Type)
	}
	if msg.Version != Version {
		l.invalid.Add(1)
		return 0, fmt.Errorf("unsupported exporter version %d", msg.Version)
	}
	if len(msg.Passes) == 0 {
		l.invalid.Add(1)
		return 0, errors.New("no passes in the batch")
	}
	if len(msg.Passes) > MaxPasses {
		l.invalid.Add(1)
		return 0, fmt.Errorf("too many passes in one batch (%d > %d)", len(msg.Passes), MaxPasses)
	}
	source := strings.ToLower(strings.TrimSpace(msg.Source))
	if source == "" {
		source = "dcs-exporter"
	}

	now := time.Now()
	seenSeq := map[int]bool{}
	prepared := make([]model.RangePass, 0, len(msg.Passes))
	var session model.RangeSession
	// Validate the whole batch before writing anything: a partial batch would
	// publish a range that never happened.
	for i := range msg.Passes {
		p := &msg.Passes[i]
		if p.Seq <= 0 {
			l.invalid.Add(1)
			return 0, fmt.Errorf("pass %d has no seq", i+1)
		}
		if seenSeq[p.Seq] {
			l.invalid.Add(1)
			return 0, fmt.Errorf("duplicate seq %d in one batch", p.Seq)
		}
		seenSeq[p.Seq] = true

		env := training.Envelope{Type: "range_pass", Session: msg.Session, Pass: p.PassPayload}
		if err := training.NormalizeEnvelope(&env, now); err != nil {
			l.invalid.Add(1)
			l.setLastError(err)
			return 0, fmt.Errorf("pass %d: %w", i+1, err)
		}
		s := env.ToSession()
		pass := env.ToPass(0)
		s.Source = source
		pass.RollDeg = p.RollDeg
		pass.TargetHealthStart = p.TargetHealthStart
		pass.TargetHealthEnd = p.TargetHealthEnd
		if msg.EndedAt > 0 && s.EndedAt == 0 {
			s.EndedAt = msg.EndedAt
		}
		session = s
		prepared = append(prepared, pass)
	}

	if l.store != nil {
		if session.MissionID == 0 {
			session.MissionID = l.store.OpenMissionID()
		}
		saved, err := l.store.SaveRangeSession(session)
		if err != nil {
			l.setLastError(err)
			return 0, err
		}
		for _, pass := range prepared {
			if _, err := l.store.SaveRangePass(saved.ID, pass); err != nil {
				l.setLastError(err)
				return 0, err
			}
		}
	}
	l.accepted.Add(uint64(len(msg.Passes)))
	return len(msg.Passes), nil
}

// Serve reads datagrams until ctx is cancelled. Ingestion runs in one worker so
// a burst of batches cannot block the socket.
func (l *Listener) Serve(ctx context.Context, conn *net.UDPConn) {
	go l.worker(ctx)
	buf := make([]byte, 64<<10)
	for {
		if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			return
		}
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if !errors.Is(err, net.ErrClosed) {
				var netErr net.Error
				if !errors.As(err, &netErr) || !netErr.Timeout() {
					log.Printf("exporter: read: %v", err)
				}
			}
			continue
		}
		payload := append([]byte(nil), buf[:n]...)
		select {
		case l.queue <- payload:
		default:
			l.dropped.Add(1)
		}
	}
}

func (l *Listener) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case payload := <-l.queue:
			if _, err := l.Ingest(payload); err != nil {
				log.Printf("exporter: %v", err)
			}
		}
	}
}

// Listen opens the exporter socket.
func Listen(addr string) (*net.UDPConn, error) {
	udpAddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	return net.ListenUDP("udp", udpAddr)
}
