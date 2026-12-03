package db

import (
	"testing"

	"dcsmanager/internal/model"
)

func TestRangeSessionsAndPasses(t *testing.T) {
	d := openTemp(t)
	lat, lng := 42.3, 41.7

	session, err := d.SaveRangeSession(model.RangeSession{
		UID:       "session-1",
		Name:      "Weapon Practice",
		Theatre:   "Caucasus",
		Aircraft:  "FA-18C_hornet",
		PilotName: "Cellar",
		StartedAt: 1_790_000_000_000,
	})
	if err != nil {
		t.Fatalf("save session: %v", err)
	}
	if session.ID == 0 {
		t.Fatal("session has no id")
	}

	first, err := d.SaveRangePass(session.ID, model.RangePass{
		Seq:        1,
		WeaponKind: "bomb",
		WeaponName: "Mk 118",
		Aircraft:   "FA-18C_hornet",
		PilotName:  "Cellar",
		Callsign:   "Colt 1-1",
		TargetLat:  &lat,
		TargetLng:  &lng,
		DistanceM:  10,
		BearingDeg: 90,
		HeadingDeg: 0,
		Quality:    "excellent",
		RealTS:     1_790_000_100_000,
	})
	if err != nil {
		t.Fatalf("save pass: %v", err)
	}
	if first.SessionID != session.ID || first.ID == 0 {
		t.Fatalf("pass = %+v", first)
	}

	// Retrying the same seq must not duplicate the row.
	duplicate, err := d.SaveRangePass(session.ID, model.RangePass{
		Seq:        1,
		WeaponKind: "bomb",
		DistanceM:  999,
		Quality:    "miss",
		RealTS:     1_790_000_100_001,
	})
	if err != nil {
		t.Fatalf("duplicate pass: %v", err)
	}
	if duplicate.DistanceM != 10 {
		t.Fatalf("duplicate overwrote the original pass: %+v", duplicate)
	}

	// A zero seq is assigned the next free number.
	auto, err := d.SaveRangePass(session.ID, model.RangePass{
		WeaponKind:  "gun",
		Aircraft:    "FA-18C_hornet",
		RoundsFired: 30,
		RoundsHit:   15,
		HitPct:      50,
		Quality:     "fair",
		RealTS:      1_790_000_100_002,
	})
	if err != nil {
		t.Fatalf("auto seq: %v", err)
	}
	if auto.Seq != 2 {
		t.Fatalf("auto seq = %d, want 2", auto.Seq)
	}

	sessions, err := d.RangeSessions(10, 0)
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].PassCount != 2 {
		t.Fatalf("sessions = %+v", sessions)
	}

	passes, err := d.RangePasses(RangeFilter{Aircraft: "FA-18C_hornet"})
	if err != nil {
		t.Fatalf("list passes: %v", err)
	}
	if len(passes) != 2 {
		t.Fatalf("passes = %d, want 2", len(passes))
	}

	guns, err := d.RangePasses(RangeFilter{WeaponKind: "gun"})
	if err != nil || len(guns) != 1 {
		t.Fatalf("gun passes = %d, %v", len(guns), err)
	}

	if _, err := d.RangeSessionByUID("session-1"); err != nil {
		t.Fatalf("session by uid: %v", err)
	}
}

func TestRangeSessionUpsertKeepsEarliestStart(t *testing.T) {
	d := openTemp(t)
	first, err := d.SaveRangeSession(model.RangeSession{UID: "s", StartedAt: 2000, Name: "old"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.SaveRangeSession(model.RangeSession{UID: "s", StartedAt: 1000, Name: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Fatalf("upsert created a new session: %d then %d", first.ID, second.ID)
	}
	if second.StartedAt != 1000 {
		t.Fatalf("started_at = %d, want the earliest", second.StartedAt)
	}
	if second.Name != "new" {
		t.Fatalf("name = %q, want new", second.Name)
	}
}
