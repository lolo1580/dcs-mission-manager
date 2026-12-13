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
		Training:  true,
		StartedAt: 1_790_000_000_000,
	})
	if err != nil {
		t.Fatalf("save session: %v", err)
	}
	if session.ID == 0 {
		t.Fatal("session has no id")
	}
	if !session.Training {
		t.Fatal("training flag was not persisted")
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

func TestRangePassAIAndUsage(t *testing.T) {
	d := openTemp(t)
	session, err := d.SaveRangeSession(model.RangeSession{
		UID: "ai-session", Callsign: "Colt 1-1", StartedAt: 1_790_000_000_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	pass, err := d.SaveRangePass(session.ID, model.RangePass{
		Seq: 1, WeaponKind: "bomb", Valid: true, DistanceM: 42, Quality: "good",
		RealTS: 1_790_000_100_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateRangePassAI(pass.ID, "Impact trop long.", "nemotron-mini:4b", 40, 8, 320, ""); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveRangeAICall(pass.ID, "nemotron-mini:4b", 40, 8, 320, true, ""); err != nil {
		t.Fatal(err)
	}
	passes, err := d.RangePassesForSession(session.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(passes) != 1 || passes[0].AIComment != "Impact trop long." || passes[0].AITokensOut != 8 {
		t.Fatalf("pass = %+v", passes)
	}
	if passes[0].AIModel != "nemotron-mini:4b" || passes[0].AILatencyMs != 320 {
		t.Fatalf("AI fields = %+v", passes[0])
	}
	usage, err := d.RangeAIUsage(0)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Calls != 1 || usage.TotalTokens != 48 || usage.AvgLatencyMs != 320 {
		t.Fatalf("usage = %+v", usage)
	}
	latest, err := d.LatestRangeSession()
	if err != nil || latest.UID != "ai-session" || latest.Callsign != "Colt 1-1" {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
}

func TestSimulatedSessionsAreHidden(t *testing.T) {
	d := openTemp(t)
	real, err := d.SaveRangeSession(model.RangeSession{UID: "real-1", StartedAt: 1000})
	if err != nil {
		t.Fatal(err)
	}
	sim, err := d.SaveRangeSession(model.RangeSession{UID: "sim-123", StartedAt: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveRangePass(real.ID, model.RangePass{Seq: 1, WeaponKind: "bomb", RealTS: 1000}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveRangePass(sim.ID, model.RangePass{Seq: 1, WeaponKind: "bomb", RealTS: 2000}); err != nil {
		t.Fatal(err)
	}
	sessions, err := d.RangeSessions(10, 0)
	if err != nil || len(sessions) != 1 || sessions[0].UID != "real-1" {
		t.Fatalf("sessions = %+v, %v", sessions, err)
	}
	passes, err := d.RangePasses(RangeFilter{})
	if err != nil || len(passes) != 1 || passes[0].SessionID != real.ID {
		t.Fatalf("passes = %+v, %v", passes, err)
	}
	latest, err := d.LatestRangeSession()
	if err != nil || latest.UID != "real-1" {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
}

func TestPurgeSimulatedRangeSessions(t *testing.T) {
	d := openTemp(t)
	real, err := d.SaveRangeSession(model.RangeSession{UID: "real-purge", StartedAt: 1000})
	if err != nil {
		t.Fatal(err)
	}
	sim, err := d.SaveRangeSession(model.RangeSession{UID: "sim-purge", StartedAt: 2000})
	if err != nil {
		t.Fatal(err)
	}
	realPass, err := d.SaveRangePass(real.ID, model.RangePass{Seq: 1, WeaponKind: "bomb", RealTS: 1000})
	if err != nil {
		t.Fatal(err)
	}
	simPass, err := d.SaveRangePass(sim.ID, model.RangePass{Seq: 1, WeaponKind: "bomb", RealTS: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SaveRangeAICall(realPass.ID, "m", 1, 1, 1, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveRangeAICall(simPass.ID, "m", 1, 1, 1, true, ""); err != nil {
		t.Fatal(err)
	}

	purged, err := d.PurgeSimulatedRangeSessions()
	if err != nil {
		t.Fatal(err)
	}
	if purged.Sessions != 1 || purged.Passes != 1 || purged.AICalls != 1 {
		t.Fatalf("purged = %+v", purged)
	}
	if _, err := d.RangeSessionByUID("sim-purge"); err == nil {
		t.Fatal("simulated session still exists")
	}
	if _, err := d.RangeSessionByUID("real-purge"); err != nil {
		t.Fatalf("real session was removed: %v", err)
	}
	usage, err := d.RangeAIUsage(0)
	if err != nil || usage.Calls != 1 {
		t.Fatalf("real AI call was removed: %+v, %v", usage, err)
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

// TestRangePassesForMissionLinksByIDAndTime covers both the explicit mission_id
// written at ingest and the legacy rows, which only carry a start time.
func TestRangePassesForMissionLinksByIDAndTime(t *testing.T) {
	d := openTemp(t)
	mid, err := d.StartMission("Free flight", "Caucasus", SourceLive)
	if err != nil {
		t.Fatal(err)
	}
	mission, err := d.MissionByID(mid)
	if err != nil {
		t.Fatal(err)
	}

	linked, err := d.SaveRangeSession(model.RangeSession{
		UID: "linked", MissionID: mid, StartedAt: mission.StartedAt + 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveRangePass(linked.ID, model.RangePass{
		Seq: 1, WeaponKind: "bomb", DistanceM: 12, RealTS: mission.StartedAt + 2000,
	}); err != nil {
		t.Fatal(err)
	}

	legacy, err := d.SaveRangeSession(model.RangeSession{
		UID: "legacy", StartedAt: mission.StartedAt + 3000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveRangePass(legacy.ID, model.RangePass{
		Seq: 1, WeaponKind: "gun", RoundsFired: 10, RoundsHit: 5, HitPct: 50,
		RealTS: mission.StartedAt + 4000,
	}); err != nil {
		t.Fatal(err)
	}

	passes, err := d.RangePassesForMission(mid, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(passes) != 2 {
		t.Fatalf("passes = %d, want 2 (linked + legacy)", len(passes))
	}

	other, err := d.StartMission("Other", "Caucasus", SourceLive)
	if err != nil {
		t.Fatal(err)
	}
	// Move the second mission far in the past: two missions can never overlap in
	// DCS, but the test creates them milliseconds apart.
	if _, err := d.sql.Exec(`UPDATE missions SET started_at = ?, ended_at = ? WHERE id = ?`,
		mission.StartedAt-10*3600_000, mission.StartedAt-9*3600_000, other); err != nil {
		t.Fatal(err)
	}
	passes, err = d.RangePassesForMission(other, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(passes) != 0 {
		t.Fatalf("unrelated mission returned %d passes", len(passes))
	}
}

// TestRangePassDerivesMilsFromSlantRange locks the angular error computation.
// MOOSE does not provide the release range, so the fields stay zero there; a
// source that does (native tracker, TITS bridge) gets mils and MOA for free.
func TestRangePassDerivesMilsFromSlantRange(t *testing.T) {
	d := openTemp(t)
	session, err := d.SaveRangeSession(model.RangeSession{UID: "angles", StartedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveRangePass(session.ID, model.RangePass{
		Seq: 1, WeaponKind: "bomb", DistanceM: 10, SlantRangeM: 3000,
	}); err != nil {
		t.Fatal(err)
	}
	passes, err := d.RangePassesForSession(session.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(passes) != 1 {
		t.Fatalf("passes = %d", len(passes))
	}
	got := passes[0]
	wantMils := 3.3333
	if got.SlantRangeM != 3000 {
		t.Fatalf("slant range = %v", got.SlantRangeM)
	}
	if diff := got.Mils - wantMils; diff > 0.01 || diff < -0.01 {
		t.Fatalf("mils = %v, want ~%v", got.Mils, wantMils)
	}
	if diff := got.MOA - wantMils*3.43775; diff > 0.05 || diff < -0.05 {
		t.Fatalf("moa = %v", got.MOA)
	}
}
