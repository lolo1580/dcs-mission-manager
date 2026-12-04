package db

import (
	"testing"

	"dcsmanager/internal/model"
)

func TestLandingScores(t *testing.T) {
	d := openTemp(t)
	first, created, err := d.SaveLanding(model.Landing{
		UID: "landing-1", SessionUID: "session-1", Aircraft: "FA-18C_hornet",
		PilotName: "Cellar", Callsign: "Colt 1-1", Airfield: "Kutaisi",
		SinkMps: 1.2, SinkFpm: 236.2, RollDeg: 2, PitchDeg: 8, SpeedMps: 65,
		Score: 91, Grade: "excellent", Training: true, RealTS: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !created || first.ID == 0 {
		t.Fatalf("first insert created=%v, id=%d", created, first.ID)
	}
	if !first.Training {
		t.Fatal("training flag was not persisted")
	}
	duplicate, created, err := d.SaveLanding(model.Landing{UID: "landing-1", Score: 1, Grade: "hard", RealTS: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("duplicate must not report a new row")
	}
	if duplicate.Score != 91 || !duplicate.Training {
		t.Fatalf("duplicate overwrote: %+v", duplicate)
	}
	if _, _, err := d.SaveLanding(model.Landing{UID: "landing-2", Airfield: "Batumi", Score: 70, Grade: "fair", RealTS: 3000}); err != nil {
		t.Fatal(err)
	}
	list, err := d.Landings(LandingFilter{Airfield: "kutaisi"})
	if err != nil || len(list) != 1 {
		t.Fatalf("filtered = %+v, %v", list, err)
	}
	latest, err := d.LatestLanding()
	if err != nil || latest.UID != "landing-2" {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
	if _, err := d.PurgeSimulatedLandings(); err != nil {
		t.Fatal(err)
	}
}
