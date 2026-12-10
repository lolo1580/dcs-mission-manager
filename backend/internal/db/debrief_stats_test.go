package db

import (
	"path/filepath"
	"testing"

	"dcsmanager/internal/model"
)

func TestDebriefStatsSeparatesPlayerKills(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kills.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	missionID, err := d.EnsureMission("IA-Hornet-AG-Gauntlet", "Caucasus")
	if err != nil {
		t.Fatal(err)
	}
	rec := model.Debrief{
		MissionID: missionID,
		Mission:   "IA-Hornet-AG-Gauntlet",
		Parsed: model.DebriefData{
			Callsign: "Cellar",
			Summary: model.DebriefSummary{
				Kills:  47,
				Pilots: []string{"Cellar"},
			},
			Events: []model.DebriefEvent{
				{Type: "kill", InitiatorPilot: "Cellar", InitiatorUnitType: "FA-18C_hornet", InitiatorCoalition: 2},
				{Type: "kill", InitiatorPilot: "Cellar", InitiatorUnitType: "FA-18C_hornet", InitiatorCoalition: 2},
				{Type: "kill", InitiatorPilot: "T-72B3", InitiatorUnitType: "T-72B3", InitiatorCoalition: 1},
			},
		},
	}
	if _, err := d.SaveDebrief(rec); err != nil {
		t.Fatal(err)
	}

	var kills int
	if err := d.QueryRow(`SELECT kills_air FROM player_stats WHERE mission_id = ?`, missionID).Scan(&kills); err != nil {
		t.Fatal(err)
	}
	if kills != 2 {
		t.Fatalf("player kills = %d, want 2 (mission total is 47)", kills)
	}

	// Simulate a row written by the old importer, which copied summary.kills.
	if _, err := d.sql.Exec(`UPDATE player_stats SET kills_air = 47 WHERE mission_id = ?`, missionID); err != nil {
		t.Fatal(err)
	}
	if err := d.BackfillDebriefStats(); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT kills_air FROM player_stats WHERE mission_id = ?`, missionID).Scan(&kills); err != nil {
		t.Fatal(err)
	}
	if kills != 2 {
		t.Fatalf("repaired player kills = %d, want 2", kills)
	}
}

// TestSaveDebriefImportsPilotStats covers a solo flight where the live hook sent
// no player snapshots: the debrief itself must populate the statistics tables.
func TestSaveDebriefImportsPilotStats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	missionID, err := d.EnsureMission("tempMission", "Caucasus")
	if err != nil {
		t.Fatal(err)
	}
	rec := model.Debrief{
		MissionID: missionID,
		Mission:   "tempMission",
		Parsed: model.DebriefData{
			Callsign: "Cellar",
			Summary: model.DebriefSummary{
				Takeoffs: 1,
				Landings: 1,
				Pilots:   []string{"Cellar"},
			},
			Events: []model.DebriefEvent{
				{Type: "takeoff", InitiatorPilot: "Cellar", InitiatorUnitType: "FA-18C_hornet", InitiatorCoalition: 2},
				{Type: "land", InitiatorPilot: "Cellar", InitiatorUnitType: "FA-18C_hornet", InitiatorCoalition: 2},
			},
		},
	}
	if _, err := d.SaveDebrief(rec); err != nil {
		t.Fatal(err)
	}

	var players, stats, landings int
	if err := d.QueryRow(`SELECT COUNT(*) FROM players`).Scan(&players); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT COUNT(*) FROM player_stats`).Scan(&stats); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT landings FROM player_stats`).Scan(&landings); err != nil {
		t.Fatal(err)
	}
	if players != 1 || stats != 1 || landings != 1 {
		t.Fatalf("players=%d stats=%d landings=%d", players, stats, landings)
	}

	// Backfilling the same debrief, or reopening the database, must not duplicate
	// the snapshot.
	if err := d.BackfillDebriefStats(); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.QueryRow(`SELECT COUNT(*) FROM player_stats`).Scan(&stats); err != nil {
		t.Fatal(err)
	}
	if stats != 1 {
		t.Fatalf("reopening duplicated stats: %d", stats)
	}
}
