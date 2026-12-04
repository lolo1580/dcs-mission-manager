package training

import (
	"strings"
	"testing"
	"time"
)

func bombEnvelope() Envelope {
	lat, lng := 42.3, 41.7
	return Envelope{
		Type: "range_pass",
		Session: SessionPayload{
			UID:       "range-1",
			Name:      "Weapon Practice",
			Theatre:   "Caucasus",
			Aircraft:  "FA-18C_hornet",
			Pilot:     "Cellar",
			StartedAt: 1_790_000_000_000,
			Training:  true,
		},
		Pass: PassPayload{
			Seq:          1,
			WeaponKind:   "bomb",
			WeaponName:   "Mk 118",
			Pilot:        "Cellar",
			Callsign:     "Colt 1-1",
			TargetName:   "Target 1",
			TargetLat:    &lat,
			TargetLng:    &lng,
			DistanceM:    96.4,
			BearingDeg:   178,
			HeadingDeg:   271,
			AltReleaseM:  1150,
			IASReleaseMs: 148,
			RealTS:       1_790_000_100_000,
		},
	}
}

func TestToSessionCarriesTraining(t *testing.T) {
	env := bombEnvelope()
	if err := NormalizeEnvelope(&env, time.Now()); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if session := env.ToSession(); !session.Training {
		t.Fatal("training flag was not carried to the model")
	}
}

func TestNormalizeBombPass(t *testing.T) {
	env := bombEnvelope()
	before := time.Now()
	if err := NormalizeEnvelope(&env, before); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if env.Pass.Quality != "fair" {
		t.Fatalf("quality = %q, want fair for 96 m", env.Pass.Quality)
	}
	if env.Pass.WeaponKind != "bomb" {
		t.Fatalf("weapon kind = %q", env.Pass.WeaponKind)
	}
	if env.Pass.Pilot != "Cellar" {
		t.Fatalf("pilot fallback = %q", env.Pass.Pilot)
	}
}

func TestNormalizeQualityAndBearing(t *testing.T) {
	env := bombEnvelope()
	env.Pass.BearingDeg = 405
	env.Pass.Quality = "Excellent"
	if err := NormalizeEnvelope(&env, time.Now()); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if env.Pass.BearingDeg != 45 {
		t.Fatalf("bearing = %v, want 45", env.Pass.BearingDeg)
	}
	if env.Pass.Quality != "excellent" {
		t.Fatalf("quality = %q", env.Pass.Quality)
	}
}

func TestNormalizeMOOSEQualityNames(t *testing.T) {
	cases := map[string]string{
		"SHACK":       "excellent",
		"EXCELLENT":   "excellent",
		"GOOD":        "good",
		"INEFFECTIVE": "fair",
		"POOR":        "poor",
	}
	for input, want := range cases {
		if got := NormalizeQuality(input); got != want {
			t.Fatalf("NormalizeQuality(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestNormalizeGunPassComputesAccuracy(t *testing.T) {
	env := bombEnvelope()
	env.Pass.WeaponKind = "cannon"
	env.Pass.DistanceM = 0
	env.Pass.RoundsFired = 40
	env.Pass.RoundsHit = 20
	if err := NormalizeEnvelope(&env, time.Now()); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if env.Pass.WeaponKind != "gun" {
		t.Fatalf("weapon kind = %q", env.Pass.WeaponKind)
	}
	if env.Pass.HitPct != 50 {
		t.Fatalf("hit pct = %v, want 50", env.Pass.HitPct)
	}
	if env.Pass.Quality != "fair" {
		t.Fatalf("quality = %q, want fair", env.Pass.Quality)
	}
}

func TestNormalizeRejectsInvalidPayloads(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Envelope)
		want   string
	}{
		{"wrong type", func(e *Envelope) { e.Type = "other" }, "unexpected payload type"},
		{"missing uid", func(e *Envelope) { e.Session.UID = "" }, "session.uid"},
		{"unknown weapon", func(e *Envelope) { e.Pass.WeaponKind = "laser" }, "unknown weaponKind"},
		{"distance", func(e *Envelope) { e.Pass.DistanceM = 50_000 }, "distanceM"},
		{"gun rounds", func(e *Envelope) { e.Pass.WeaponKind = "gun"; e.Pass.RoundsFired = 0 }, "roundsFired"},
		{"gun hits", func(e *Envelope) {
			e.Pass.WeaponKind = "gun"
			e.Pass.RoundsFired = 10
			e.Pass.RoundsHit = 11
		}, "roundsHit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := bombEnvelope()
			tc.mutate(&env)
			err := NormalizeEnvelope(&env, time.Now())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}
