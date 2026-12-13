package exporter

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"

	"dcsmanager/internal/model"
	"dcsmanager/internal/training"
)

type fakeStore struct {
	mu       sync.Mutex
	sessions map[string]model.RangeSession
	passes   []model.RangePass
}

func newFakeStore() *fakeStore {
	return &fakeStore{sessions: map[string]model.RangeSession{}}
}

func (f *fakeStore) OpenMissionID() int64 { return 7 }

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

func validMessage() Message {
	return Message{
		Type:    "exporter",
		Version: Version,
		Source:  "dcs-exporter",
		Session: trainingSession(),
		Passes: []Pass{
			{
				PassPayload:       bombPass(1),
				RollDeg:           5,
				TargetHealthStart: 100,
				TargetHealthEnd:   40,
			},
			{PassPayload: gunPass(2)},
		},
	}
}

func TestIngestStoresSessionAndPassesWithExtras(t *testing.T) {
	store := newFakeStore()
	l := NewListener(store)
	msg := validMessage()
	payload, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}

	n, err := l.Ingest(payload)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if n != 2 {
		t.Fatalf("accepted = %d, want 2", n)
	}
	session := store.sessions[msg.Session.UID]
	if session.Source != "dcs-exporter" {
		t.Fatalf("source = %q", session.Source)
	}
	if session.MissionID != 7 {
		t.Fatalf("mission id = %d, want 7", session.MissionID)
	}
	if len(store.passes) != 2 {
		t.Fatalf("passes = %d", len(store.passes))
	}
	bomb := store.passes[0]
	if bomb.RollDeg != 5 || bomb.TargetHealthStart != 100 || bomb.TargetHealthEnd != 40 {
		t.Fatalf("extras were not carried: %+v", bomb)
	}
	if bomb.SlantRangeM != 3000 {
		t.Fatalf("slant range = %v", bomb.SlantRangeM)
	}
	if gun := store.passes[1]; gun.WeaponKind != "gun" || gun.RoundsFired != 30 || gun.RoundsHit != 9 {
		t.Fatalf("gun pass = %+v", gun)
	}
}

func TestIngestRejectsBadBatches(t *testing.T) {
	store := newFakeStore()
	l := NewListener(store)

	bad := func(mutate func(*Message)) []byte {
		msg := validMessage()
		mutate(&msg)
		payload, _ := json.Marshal(msg)
		return payload
	}

	cases := map[string][]byte{
		"wrong type":    bad(func(m *Message) { m.Type = "range_pass" }),
		"wrong version": bad(func(m *Message) { m.Version = 2 }),
		"no passes":     bad(func(m *Message) { m.Passes = nil }),
		"zero seq": bad(func(m *Message) {
			m.Passes[0].Seq = 0
		}),
		"duplicate seq": bad(func(m *Message) {
			m.Passes[1].Seq = m.Passes[0].Seq
		}),
		"bad weapon": bad(func(m *Message) {
			m.Passes[0].WeaponKind = "laser"
		}),
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := l.Ingest(payload); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	if len(store.passes) != 0 {
		t.Fatalf("a rejected batch wrote %d passes", len(store.passes))
	}
	if got := l.Stats().Invalid; got == 0 {
		t.Fatal("invalid counter did not move")
	}
}

func trainingSession() training.SessionPayload {
	return training.SessionPayload{
		UID: "exp-1", Name: "Native", Theatre: "Caucasus",
		Aircraft: "FA-18C_hornet", Pilot: "Cellar", Callsign: "Colt 1-1",
		Training: true,
	}
}

func bombPass(seq int) training.PassPayload {
	return training.PassPayload{
		Seq: seq, WeaponKind: "bomb", WeaponName: "Mk 82",
		DistanceM: 12, BearingDeg: 90, HeadingDeg: 45,
		AltReleaseM: 1000, IASReleaseMs: 200, SlantRangeM: 3000,
	}
}

func gunPass(seq int) training.PassPayload {
	return training.PassPayload{
		Seq: seq, WeaponKind: "gun", WeaponName: "M61A2",
		RoundsFired: 30, RoundsHit: 9, HitPct: 30,
	}
}

func TestServeAcceptsDatagram(t *testing.T) {
	store := newFakeStore()
	l := NewListener(store)
	conn, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.Serve(ctx, conn)

	payload, _ := json.Marshal(validMessage())
	client, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Write(payload); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		store.mu.Lock()
		n := len(store.passes)
		store.mu.Unlock()
		if n == 2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the datagram was not ingested in time")
}
