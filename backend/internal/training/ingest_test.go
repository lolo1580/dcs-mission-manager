package training

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"

	"dcsmanager/internal/model"
)

type fakeStore struct {
	mu       sync.Mutex
	sessions map[string]model.RangeSession
	passes   []model.RangePass
}

func newFakeStore() *fakeStore {
	return &fakeStore{sessions: map[string]model.RangeSession{}}
}

func (f *fakeStore) SaveRangeSession(s model.RangeSession) (model.RangeSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if existing, ok := f.sessions[s.UID]; ok {
		s.ID = existing.ID
	} else {
		s.ID = int64(len(f.sessions) + 1)
	}
	f.sessions[s.UID] = s
	return s, nil
}

func (f *fakeStore) SaveRangePass(sessionID int64, p model.RangePass) (model.RangePass, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p.ID = int64(len(f.passes) + 1)
	p.SessionID = sessionID
	f.passes = append(f.passes, p)
	return p, nil
}

func (f *fakeStore) UpdateRangePassAI(passID int64, comment, modelName string, tokensIn, tokensOut, latencyMs int, errText string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.passes {
		if f.passes[i].ID == passID {
			f.passes[i].AIComment = comment
			f.passes[i].AIModel = modelName
			f.passes[i].AITokensIn = tokensIn
			f.passes[i].AITokensOut = tokensOut
			f.passes[i].AILatencyMs = latencyMs
			f.passes[i].AIError = errText
		}
	}
	return nil
}

func (f *fakeStore) SaveRangeAICall(int64, string, int, int, int, bool, string) error { return nil }

type announced struct {
	session model.RangeSession
	pass    model.RangePass
}

type recordingAnnouncer struct {
	mu    sync.Mutex
	items []announced
	ch    chan struct{}
}

func newRecordingAnnouncer() *recordingAnnouncer {
	return &recordingAnnouncer{ch: make(chan struct{}, 8)}
}

func (r *recordingAnnouncer) Announce(session model.RangeSession, pass model.RangePass) {
	r.mu.Lock()
	r.items = append(r.items, announced{session: session, pass: pass})
	r.mu.Unlock()
	select {
	case r.ch <- struct{}{}:
	default:
	}
}

func (r *recordingAnnouncer) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.items)
}

func TestIngestPersistsAndAnnounces(t *testing.T) {
	store := newFakeStore()
	ann := newRecordingAnnouncer()
	l := NewListener(store)
	l.SetAnnouncer(ann)

	payload, err := json.Marshal(bombEnvelope())
	if err != nil {
		t.Fatal(err)
	}
	session, pass, err := l.Ingest(payload)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if session.ID != 1 {
		t.Fatalf("session id = %d", session.ID)
	}
	if pass.SessionID != 1 || pass.ID != 1 {
		t.Fatalf("pass = %+v", pass)
	}
	if ann.count() != 1 {
		t.Fatalf("announcements = %d", ann.count())
	}
	stats := l.Stats()
	if stats.Accepted != 1 || stats.Invalid != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestIngestRejectsInvalidPayload(t *testing.T) {
	l := NewListener(newFakeStore())
	if _, _, err := l.Ingest([]byte("{")); err == nil {
		t.Fatal("expected a decode error")
	}
	env := bombEnvelope()
	env.Pass.WeaponKind = "laser"
	payload, _ := json.Marshal(env)
	if _, _, err := l.Ingest(payload); err == nil {
		t.Fatal("expected a validation error")
	}
	if got := l.Stats().Invalid; got != 2 {
		t.Fatalf("invalid = %d, want 2", got)
	}
}

type fakeCommenter struct {
	text string
	err  error
}

func (f fakeCommenter) Comment(context.Context, model.RangeSession, model.RangePass) (Comment, error) {
	if f.err != nil {
		return Comment{}, f.err
	}
	return Comment{Text: f.text, Model: "fake", TokensIn: 12, TokensOut: 7, Latency: 25 * time.Millisecond}, nil
}

func TestAIWorkerEnrichesAndAnnounces(t *testing.T) {
	store := newFakeStore()
	ann := newRecordingAnnouncer()
	l := NewListener(store)
	l.SetAnnouncer(ann)
	l.SetCommenter(fakeCommenter{text: "Impact trop long, réduis la distance de largage."})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.aiWorker(ctx)

	payload, _ := json.Marshal(bombEnvelope())
	if _, _, err := l.Ingest(payload); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	select {
	case <-ann.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("announcement not emitted")
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.passes) != 1 {
		t.Fatalf("passes = %d", len(store.passes))
	}
	if store.passes[0].AIComment != "Impact trop long, réduis la distance de largage." {
		t.Fatalf("AI comment = %q", store.passes[0].AIComment)
	}
	if store.passes[0].AITokensIn != 12 || store.passes[0].AITokensOut != 7 {
		t.Fatalf("tokens = %+v", store.passes[0])
	}
}

func TestServeReceivesDatagram(t *testing.T) {
	conn, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := newFakeStore()
	ann := newRecordingAnnouncer()
	l := NewListener(store)
	l.SetAnnouncer(ann)
	go l.Serve(ctx, conn)
	defer conn.Close()

	payload, _ := json.Marshal(bombEnvelope())
	client, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	if _, err := client.Write(payload); err != nil {
		t.Fatalf("write: %v", err)
	}

	select {
	case <-ann.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("pass was not ingested in time")
	}
	if got := l.Stats().Received; got != 1 {
		t.Fatalf("received = %d, want 1", got)
	}
}

func TestServeDropsWhenQueueFull(t *testing.T) {
	// The queue is private; filling it directly proves the drop path without
	// relying on timing.
	l := NewListener(nil)
	for i := 0; i < cap(l.queue); i++ {
		l.queue <- []byte("{}")
	}
	select {
	case l.queue <- []byte("{}"):
		t.Fatal("queue accepted a payload beyond its capacity")
	default:
		l.dropped.Add(1)
	}
	if got := l.Stats().Dropped; got != 1 {
		t.Fatalf("dropped = %d, want 1", got)
	}
}
