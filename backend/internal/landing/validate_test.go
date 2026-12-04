package landing

import (
	"testing"
	"time"
)

func validEnvelope() Envelope {
	return Envelope{
		Type: "landing",
		Session: SessionPayload{
			UID: "session-1", Aircraft: "FA-18C_hornet", Pilot: "Cellar", Callsign: "Colt 1-1",
			Training: true,
		},
		Landing: LandingPayload{
			UID: "landing-1", Aircraft: "FA-18C_hornet", Pilot: "Cellar", Callsign: "Colt 1-1",
			Airfield: "Kutaisi", SinkMps: 1.2, RollDeg: 2, PitchDeg: 8, SpeedMps: 65,
		},
	}
}

func TestNormalizeLandingComputesGrade(t *testing.T) {
	env := validEnvelope()
	if err := Normalize(&env, time.Now()); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	item := env.ToLanding(1)
	if item.Score < 75 || item.Score > 100 {
		t.Fatalf("score = %d", item.Score)
	}
	if item.Grade == "" {
		t.Fatal("missing grade")
	}
	if item.SinkFpm < 200 || item.SinkFpm > 260 {
		t.Fatalf("sink fpm = %v", item.SinkFpm)
	}
	if !item.Training {
		t.Fatal("training flag was not carried to the model")
	}
}

func TestNormalizeRejectsBadLanding(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Envelope)
	}{
		{"type", func(e *Envelope) { e.Type = "range_pass" }},
		{"uid", func(e *Envelope) { e.Landing.UID = "" }},
		{"sink", func(e *Envelope) { e.Landing.SinkMps = 100 }},
		{"roll", func(e *Envelope) { e.Landing.RollDeg = 100 }},
		{"speed", func(e *Envelope) { e.Landing.SpeedMps = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnvelope()
			tc.mutate(&env)
			if err := Normalize(&env, time.Now()); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestScoreTurnGrades(t *testing.T) {
	cases := []struct {
		sink, roll, pitch float64
		want              string
	}{
		{0.5, 0, 8, "excellent"},
		{2.0, 2, 8, "good"},
		{3.0, 3, 8, "fair"},
		{6.0, 6, 8, "hard"},
	}
	for _, tc := range cases {
		_, grade := ScoreTurn(tc.sink, tc.roll, tc.pitch)
		if grade != tc.want {
			t.Fatalf("ScoreTurn(%v,%v,%v) = %q, want %q", tc.sink, tc.roll, tc.pitch, grade, tc.want)
		}
	}
}
