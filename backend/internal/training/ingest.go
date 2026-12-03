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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dcsmanager/internal/model"
)

// Store is the subset of the persistence layer ingestion needs.
type Store interface {
	SaveRangeSession(model.RangeSession) (model.RangeSession, error)
	SaveRangePass(sessionID int64, pass model.RangePass) (model.RangePass, error)
	UpdateRangePassAI(passID int64, comment, modelName string, tokensIn, tokensOut, latencyMs int, errText string) error
	SaveRangeAICall(passID int64, modelName string, promptTokens, completionTokens, latencyMs int, ok bool, errText string) error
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

	commenterMu sync.RWMutex
	commenter   Commenter

	addr string
	conn *net.UDPConn

	queue   chan []byte
	aiQueue chan aiJob
	ai      int

	// listening is true while the read loop runs.
	listening atomic.Bool

	received      atomic.Uint64
	accepted      atomic.Uint64
	invalid       atomic.Uint64
	dropped       atomic.Uint64
	persistErrors atomic.Uint64
	aiDropped     atomic.Uint64
	aiCompleted   atomic.Uint64
	aiFailed      atomic.Uint64
	lastPassAt    atomic.Int64

	mu        sync.Mutex
	lastError string

	// onPass, when set, is called after a pass is accepted (for SSE fan-out).
	onPass func(model.RangeSession, model.RangePass)
	// onAIPass is called after the AI comment is stored.
	onAIPass func(model.RangePass)
}

type aiJob struct {
	session model.RangeSession
	pass    model.RangePass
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
	AIDropped     uint64 `json:"aiDropped"`
	AICompleted   uint64 `json:"aiCompleted"`
	AIFailed      uint64 `json:"aiFailed"`
	LastPassAt    int64  `json:"lastPassAt,omitempty"`
	LastError     string `json:"lastError,omitempty"`
}

// NewListener creates a listener writing to store. A nil store keeps validation
// and announcements working without persistence (useful in tests).
func NewListener(store Store) *Listener {
	return &Listener{
		store:   store,
		queue:   make(chan []byte, 512),
		aiQueue: make(chan aiJob, 256),
		ai:      2,
	}
}

// SetAnnouncer installs the optional radio announcer. A nil announcer disables
// announcements.
func (l *Listener) SetAnnouncer(a Announcer) { l.announcer = a }

// SetOnPass installs an optional callback invoked after each accepted pass. It
// must be cheap and non-blocking.
func (l *Listener) SetOnPass(fn func(model.RangeSession, model.RangePass)) { l.onPass = fn }

// SetCommenter installs the optional AI comment generator. When it is set, the
// pass is persisted first and announced after the comment is generated, so the
// radio uses the AI sentence. The socket reader never waits for the LLM.
func (l *Listener) SetCommenter(c Commenter) {
	l.commenterMu.Lock()
	l.commenter = c
	l.commenterMu.Unlock()
}

func (l *Listener) getCommenter() Commenter {
	l.commenterMu.RLock()
	defer l.commenterMu.RUnlock()
	return l.commenter
}

// AIEnabled reports whether the simulation endpoint should run the LLM stage.
func (l *Listener) AIEnabled() bool { return l.getCommenter() != nil }

// SetAIWorkers changes the number of concurrent comment generators.
func (l *Listener) SetAIWorkers(n int) {
	if n > 0 {
		l.ai = n
	}
}

// SetOnAIPass installs a callback invoked after an AI comment is stored.
func (l *Listener) SetOnAIPass(fn func(model.RangePass)) { l.onAIPass = fn }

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
	// Start the AI workers even when the commenter is not configured yet: the
	// Settings tab can enable AI comments at runtime.
	for i := 0; i < l.ai; i++ {
		worker.Add(1)
		go func() {
			defer worker.Done()
			l.aiWorker(workerCtx)
		}()
	}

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
	// Simulated passes (session UID "sim-") are persisted and traced by the
	// /api/range/simulate endpoint, which runs the LLM/TTS/SRS stages itself.
	// Skipping the normal pipeline here avoids a duplicate radio call.
	if strings.HasPrefix(session.UID, "sim-") {
		// no automatic AI or radio
	} else if l.getCommenter() != nil && l.store != nil && pass.ID > 0 {
		l.enqueueAI(aiJob{session: session, pass: pass})
	} else {
		l.announce(session, pass)
	}
	if l.onPass != nil {
		l.onPass(session, pass)
	}
	return session, pass, nil
}

func (l *Listener) enqueueAI(job aiJob) {
	select {
	case l.aiQueue <- job:
	default:
		l.aiDropped.Add(1)
		// Better a deterministic radio call than silence.
		l.announce(job.session, job.pass)
	}
}

func (l *Listener) announce(session model.RangeSession, pass model.RangePass) {
	if l.announcer != nil {
		l.announcer.Announce(session, pass)
	}
}

func (l *Listener) aiWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-l.aiQueue:
			pass, _, err := l.Enrich(ctx, job.session, job.pass)
			if err != nil {
				l.aiFailed.Add(1)
				if !errors.Is(err, errCommenterDisabled) {
					log.Printf("range: AI comment failed: %v", err)
				}
				// Deterministic phrase: the radio never goes silent because the
				// LLM is down.
				l.announce(job.session, job.pass)
				continue
			}
			l.aiCompleted.Add(1)
			if l.onAIPass != nil {
				l.onAIPass(pass)
			}
			l.announce(job.session, pass)
		}
	}
}

var errCommenterDisabled = errors.New("AI commenter is disabled")

// Enrich runs one AI comment synchronously and persists it. It is shared by the
// background worker and the simulation endpoint.
func (l *Listener) Enrich(ctx context.Context, session model.RangeSession, pass model.RangePass) (model.RangePass, Comment, error) {
	commenter := l.getCommenter()
	if commenter == nil {
		return pass, Comment{}, errCommenterDisabled
	}
	comment, err := commenter.Comment(ctx, session, pass)
	if err != nil {
		l.setLastError(err)
		if l.store != nil && pass.ID > 0 {
			_ = l.store.UpdateRangePassAI(pass.ID, "", "", 0, 0, 0, err.Error())
			_ = l.store.SaveRangeAICall(pass.ID, "", 0, 0, 0, false, err.Error())
		}
		return pass, comment, err
	}
	pass.AIComment = comment.Text
	pass.AIModel = comment.Model
	pass.AITokensIn = comment.TokensIn
	pass.AITokensOut = comment.TokensOut
	pass.AILatencyMs = int(comment.Latency / time.Millisecond)
	pass.AIError = ""
	if l.store != nil && pass.ID > 0 {
		_ = l.store.UpdateRangePassAI(pass.ID, comment.Text, comment.Model,
			comment.TokensIn, comment.TokensOut, pass.AILatencyMs, "")
		_ = l.store.SaveRangeAICall(pass.ID, comment.Model,
			comment.TokensIn, comment.TokensOut, pass.AILatencyMs, true, "")
	}
	return pass, comment, nil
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
		AIDropped:     l.aiDropped.Load(),
		AICompleted:   l.aiCompleted.Load(),
		AIFailed:      l.aiFailed.Load(),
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
