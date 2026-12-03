package training

import (
	"math"
	"testing"

	"dcsmanager/internal/model"
)

func pass(session int64, kind string, distance, bearing, heading float64) model.RangePass {
	return model.RangePass{
		SessionID:  session,
		WeaponKind: kind,
		DistanceM:  distance,
		BearingDeg: bearing,
		HeadingDeg: heading,
		Aircraft:   "FA-18C_hornet",
		WeaponName: "Mk 118",
		PilotName:  "Cellar",
		Callsign:   "Colt 1-1",
		Quality:    QualityForDistance(distance),
	}
}

func TestSummarizeCEP(t *testing.T) {
	passes := []model.RangePass{
		pass(1, "bomb", 10, 0, 0),
		pass(1, "bomb", 20, 0, 0),
		pass(1, "bomb", 30, 0, 0),
		pass(1, "bomb", 40, 0, 0),
		pass(1, "bomb", 100, 0, 0),
		{SessionID: 2, WeaponKind: "gun", RoundsFired: 100, RoundsHit: 50, Quality: "fair", Valid: true},
	}
	ov := Summarize(passes)
	if ov.Passes != 6 || ov.ScoredPasses != 5 || ov.GunPasses != 1 {
		t.Fatalf("counts = %+v", ov)
	}
	if ov.Sessions != 2 {
		t.Fatalf("sessions = %d, want 2", ov.Sessions)
	}
	if ov.CEPM != 30 {
		t.Fatalf("CEP = %v, want 30", ov.CEPM)
	}
	if ov.GunPct != 50 {
		t.Fatalf("gun pct = %v", ov.GunPct)
	}
}

func TestAnalyzeBiasAlongAndCross(t *testing.T) {
	// Heading north: a bearing of 0 is beyond the target, 90 is to the right.
	passes := []model.RangePass{
		pass(1, "bomb", 40, 0, 0),
		pass(1, "bomb", 40, 90, 0),
	}
	bias := AnalyzeBias(passes)
	if bias.LongShort != "long" {
		t.Fatalf("long/short = %q (along %v)", bias.LongShort, bias.MeanAlongM)
	}
	if bias.LeftRight != "right" {
		t.Fatalf("left/right = %q (cross %v)", bias.LeftRight, bias.MeanCrossM)
	}
	if math.Abs(bias.MeanAlongM-20) > 0.2 {
		t.Fatalf("mean along = %v, want 20", bias.MeanAlongM)
	}
}

func TestClockHour(t *testing.T) {
	cases := map[float64]int{0: 12, 30: 1, 90: 3, 180: 6, 270: 9, 359: 12}
	for bearing, want := range cases {
		if got := ClockHour(bearing); got != want {
			t.Fatalf("ClockHour(%v) = %d, want %d", bearing, got, want)
		}
	}
}

func TestDebriefMentionsCEP(t *testing.T) {
	ov := Summarize([]model.RangePass{pass(1, "bomb", 45, 0, 0)})
	text := Debrief(ov, AnalyzeBias([]model.RangePass{pass(1, "bomb", 45, 0, 0)}), "fr")
	if text == "" {
		t.Fatal("empty debrief")
	}
	if !contains(text, "CEP") {
		t.Fatalf("debrief does not mention CEP: %q", text)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
