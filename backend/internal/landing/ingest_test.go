package landing

import (
	"encoding/json"
	"errors"
	"testing"

	"dcsmanager/internal/model"
)

type memoryStore struct {
	rows    map[string]model.Landing
	nextID  int64
	inserts int
}

func (m *memoryStore) SaveLanding(l model.Landing) (model.Landing, bool, error) {
	if existing, ok := m.rows[l.UID]; ok {
		return existing, false, nil
	}
	m.nextID++
	l.ID = m.nextID
	m.rows[l.UID] = l
	m.inserts++
	return l, true, nil
}

func TestIngestSkipsDuplicateNotification(t *testing.T) {
	env := validEnvelope()
	payload, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	store := &memoryStore{rows: map[string]model.Landing{}}
	l := NewListener(store)
	calls := 0
	l.SetOnLanding(func(model.Landing) { calls++ })

	first, err := l.Ingest(payload)
	if err != nil {
		t.Fatal(err)
	}
	second, err := l.Ingest(payload)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == 0 || second.ID != first.ID {
		t.Fatalf("ids = %d and %d", first.ID, second.ID)
	}
	if calls != 1 {
		t.Fatalf("callback calls = %d, want 1", calls)
	}
	if store.inserts != 1 {
		t.Fatalf("inserts = %d, want 1", store.inserts)
	}
	stats := l.Stats()
	if stats.Persisted != 1 || stats.Accepted != 1 || stats.Duplicates != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestIngestReportsStoreFailure(t *testing.T) {
	env := validEnvelope()
	payload, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	l := NewListener(failingStore{})
	if _, err := l.Ingest(payload); err == nil {
		t.Fatal("expected a store error")
	}
	if stats := l.Stats(); stats.Accepted != 0 || stats.Persisted != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

type failingStore struct{}

func (failingStore) SaveLanding(model.Landing) (model.Landing, bool, error) {
	return model.Landing{}, false, errors.New("disk full")
}
