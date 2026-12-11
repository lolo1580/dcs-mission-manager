package db

import (
	"path/filepath"
	"testing"

	"dcsmanager/internal/model"
)

func replayDB(t *testing.T) *DB {
	t.Helper()
	database, err := Open(filepath.Join(t.TempDir(), "replay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func TestMissionTrackDecimatesAndKeepsEndpoints(t *testing.T) {
	database := replayDB(t)
	missionID, err := database.StartMission("Replay", "Caucasus", SourceTest)
	if err != nil {
		t.Fatal(err)
	}

	var samples []model.Sample
	for i := 1; i <= 10; i++ {
		samples = append(samples, model.Sample{
			UnitID: "u1", Name: "Viper", Type: "F-16C_50", Coalition: "blue",
			Category: "plane", Lat: float64(i), Lng: float64(i * 2),
			Alt: 1000, Heading: float64(i * 10), Ownship: true,
			RealTS: int64(i) * 1000,
		})
	}
	for i := 1; i <= 4; i++ {
		samples = append(samples, model.Sample{
			UnitID: "u2", Type: "T-72B", Coalition: "red", Category: "ground",
			Lat: float64(i), Lng: float64(i), RealTS: int64(4000 + i*1000),
		})
	}
	if err := database.SaveSamples(missionID, samples); err != nil {
		t.Fatal(err)
	}

	track, err := database.MissionTrack(missionID, 6, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(track.Units) != 2 {
		t.Fatalf("units = %d, want 2", len(track.Units))
	}
	if !track.Truncated {
		t.Fatal("a 14-sample mission decimated to 6 points should be truncated")
	}
	byID := map[string]model.TrackUnit{}
	for _, unit := range track.Units {
		byID[unit.UnitID] = unit
	}
	if got := len(byID["u1"].Points); got != 4 {
		t.Fatalf("u1 points = %d, want 4", got)
	}
	if first, last := byID["u1"].Points[0], byID["u1"].Points[len(byID["u1"].Points)-1]; first.TS != 1000 || last.TS != 10000 {
		t.Fatalf("u1 endpoints = %d..%d, want 1000..10000", first.TS, last.TS)
	}
	u2 := byID["u2"].Points
	if len(u2) < 2 || u2[0].TS != 5000 || u2[len(u2)-1].TS != 8000 {
		t.Fatalf("u2 points = %+v, want 5000..8000", u2)
	}
	if !byID["u1"].Ownship || byID["u1"].Name != "Viper" {
		t.Fatalf("u1 metadata = %+v", byID["u1"])
	}
	if track.From != 1000 || track.To != 10000 {
		t.Fatalf("bounds = %d..%d, want 1000..10000", track.From, track.To)
	}
}

func TestMissionTrackFiltersUnitsAndKeepsDetail(t *testing.T) {
	database := replayDB(t)
	missionID, err := database.StartMission("Detail", "Caucasus", SourceTest)
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	for i := 1; i <= 20; i++ {
		samples = append(samples, model.Sample{
			UnitID: "u1", Type: "A-10C_2", RealTS: int64(i) * 1000,
			Lat: float64(i), Lng: float64(i),
		})
	}
	for i := 1; i <= 5; i++ {
		samples = append(samples, model.Sample{
			UnitID: "u2", Type: "Su-27", RealTS: int64(i) * 1000,
			Lat: float64(i), Lng: float64(i),
		})
	}
	if err := database.SaveSamples(missionID, samples); err != nil {
		t.Fatal(err)
	}

	track, err := database.MissionTrack(missionID, 4000, []string{"u1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(track.Units) != 1 || track.Units[0].UnitID != "u1" {
		t.Fatalf("units = %+v, want only u1", track.Units)
	}
	if got := len(track.Units[0].Points); got != 20 {
		t.Fatalf("u1 points = %d, want all 20", got)
	}
	if track.Truncated {
		t.Fatal("a single unit under the budget should not be truncated")
	}
}

func TestMissionTrackEmptyMissionAndLosses(t *testing.T) {
	database := replayDB(t)
	missionID, err := database.StartMission("Empty", "Caucasus", SourceTest)
	if err != nil {
		t.Fatal(err)
	}
	track, err := database.MissionTrack(missionID, 1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(track.Units) != 0 || len(track.Losses) != 0 {
		t.Fatalf("empty mission = %+v", track)
	}
	if track.From == 0 || track.To < track.From {
		t.Fatalf("empty mission bounds = %d..%d", track.From, track.To)
	}

	if err := database.SaveLoss(missionID, model.Sample{
		UnitID: "gone", Type: "MiG-21bis", Coalition: "red",
		Lat: 44.5, Lng: 39.5, Alt: 1200,
	}); err != nil {
		t.Fatal(err)
	}
	track, err = database.MissionTrack(missionID, 1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(track.Losses) != 1 || track.Losses[0].UnitID != "gone" {
		t.Fatalf("losses = %+v", track.Losses)
	}
	if track.To < track.Losses[0].TS {
		t.Fatalf("track end %d before loss %d", track.To, track.Losses[0].TS)
	}
}

func TestMissionByID(t *testing.T) {
	database := replayDB(t)
	missionID, err := database.StartMission("Named Sortie", "Syria", SourceTest)
	if err != nil {
		t.Fatal(err)
	}
	mission, err := database.MissionByID(missionID)
	if err != nil {
		t.Fatal(err)
	}
	if mission.Name != "Named Sortie" || mission.Theatre != "Syria" || mission.Source != SourceTest {
		t.Fatalf("mission = %+v", mission)
	}
}

// TestMissionTrackNormalizesLegacyCoalition keeps replays recorded before the
// export scripts were normalised readable: those rows still say "Enemies" and
// "Allies", which used to render as an unknown (yellow) side.
func TestMissionTrackNormalizesLegacyCoalition(t *testing.T) {
	database := replayDB(t)
	missionID, err := database.StartMission("Legacy", "Caucasus", SourceTest)
	if err != nil {
		t.Fatal(err)
	}
	samples := []model.Sample{
		{UnitID: "u1", Name: "Viper", Type: "F-16C_50", Coalition: "Enemies",
			Lat: 42, Lng: 41, RealTS: 1000, Ownship: true},
		{UnitID: "u2", Name: "Flanker", Type: "Su-27", Coalition: "Allies",
			Lat: 42.1, Lng: 41.1, RealTS: 2000},
	}
	if err := database.SaveSamples(missionID, samples); err != nil {
		t.Fatal(err)
	}
	track, err := database.MissionTrack(missionID, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"u1": "red", "u2": "blue"}
	for _, unit := range track.Units {
		if unit.Coalition != want[unit.UnitID] {
			t.Errorf("%s coalition = %q, want %q", unit.UnitID, unit.Coalition, want[unit.UnitID])
		}
	}
}
