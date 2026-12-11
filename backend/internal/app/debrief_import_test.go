package app

import (
	"os"
	"path/filepath"
	"testing"

	"dcsmanager/internal/config"
	"dcsmanager/internal/db"
)

const testDebrief = `mission_file_path	=	".\\Missions\\Test Flight.miz"
callsign	=	"Cellar"
world_state = {}
mission_time	=	600
result	=	0
events =
{
	[1] = { type = "mission start", event_id = 1, t = 0 },
	[2] = { type = "takeoff", initiatorPilotName = "Cellar", initiator_unit_type = "FA-18C_hornet", initiator_coalition = 2, t = 10, event_id = 2 },
	[3] = { type = "land", initiatorPilotName = "Cellar", initiator_unit_type = "FA-18C_hornet", t = 500, event_id = 3 },
	[4] = { type = "mission end", comment = "winner: , msg: ", t = 600, event_id = 4 },
}
`

func TestImportLastDebrief(t *testing.T) {
	root := t.TempDir()
	database, err := db.Open(filepath.Join(root, "import.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	missionID, err := database.StartMission("Live session", "Caucasus", db.SourceLive)
	if err != nil {
		t.Fatal(err)
	}

	savedGames := filepath.Join(root, "Saved Games")
	if err := os.MkdirAll(filepath.Join(savedGames, "Logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(savedGames, "Logs", "debrief.log")
	if err := os.WriteFile(path, []byte(testDebrief), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{SavedGames: savedGames, Theatre: "Caucasus"}
	importLastDebrief(database, cfg)
	list, err := database.Debriefs(1)
	if err != nil || len(list) != 1 {
		t.Fatalf("debriefs = %+v, %v", list, err)
	}
	if list[0].MissionID != missionID || list[0].Mission != "Test Flight" {
		t.Fatalf("debrief = %+v", list[0])
	}
	if open := database.OpenMissionID(); open != 0 {
		t.Fatalf("mission %d should be closed after importing its debrief", open)
	}

	// A second startup sees the same file and must not insert a duplicate.
	importLastDebrief(database, cfg)
	list, err = database.Debriefs(2)
	if err != nil || len(list) != 1 {
		t.Fatalf("after second import: %+v, %v", list, err)
	}
}

// TestImportLastDebriefClosesTheMissionItCreates covers the startup path where no
// session is open: the import creates the mission. That mission used to stay
// open, so the tracker appended the next flight's samples to an already finished
// debrief mission.
func TestImportLastDebriefClosesTheMissionItCreates(t *testing.T) {
	root := t.TempDir()
	database, err := db.Open(filepath.Join(root, "import-only.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	savedGames := filepath.Join(root, "Saved Games")
	if err := os.MkdirAll(filepath.Join(savedGames, "Logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(savedGames, "Logs", "debrief.log"), []byte(testDebrief), 0o644); err != nil {
		t.Fatal(err)
	}

	importLastDebrief(database, config.Config{SavedGames: savedGames, Theatre: "Caucasus"})

	if open := database.OpenMissionID(); open != 0 {
		t.Fatalf("mission %d should be closed after the debrief import", open)
	}
	list, err := database.Debriefs(1)
	if err != nil || len(list) != 1 {
		t.Fatalf("debriefs = %+v, %v", list, err)
	}
	mission, err := database.MissionByID(list[0].MissionID)
	if err != nil {
		t.Fatal(err)
	}
	if mission.EndedAt == 0 {
		t.Fatal("the imported mission must carry an end time")
	}
}
