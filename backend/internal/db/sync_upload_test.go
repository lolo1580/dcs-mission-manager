package db

import (
	"path/filepath"
	"testing"

	"dcsmanager/internal/model"
)

func syncTestDB(t *testing.T) *DB {
	t.Helper()
	database, err := Open(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

// TestMissionUploadOutbox locks the fix for the periodic sync that used to
// resend every mission every 15 minutes. A mission is exported once, cleared,
// then exported again only when new data (a debrief) arrives.
func TestMissionUploadOutbox(t *testing.T) {
	database := syncTestDB(t)
	id, err := database.StartMission("Sortie", "Caucasus", SourceLive)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.EndOpenMission(""); err != nil {
		t.Fatal(err)
	}

	missions, err := database.ExportMissions(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) != 1 || missions[0].ExternalID != id {
		t.Fatalf("first export = %+v", missions)
	}
	if err := database.MarkMissionsUploaded(missions); err != nil {
		t.Fatal(err)
	}
	missions, err = database.ExportMissions(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) != 0 {
		t.Fatalf("unchanged mission was exported again: %+v", missions)
	}

	// A debrief that arrives after the upload must send the mission again.
	if _, err := database.SaveDebrief(model.Debrief{
		MissionID: id, Mission: "Sortie", Raw: "debrief", Size: 7,
	}); err != nil {
		t.Fatal(err)
	}
	missions, err = database.ExportMissions(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) != 1 {
		t.Fatalf("debrief did not mark the mission dirty: %+v", missions)
	}
}

// TestMarkUploadedKeepsConcurrentChanges covers a mission that receives data
// while the upload is in flight: clearing on the old last activity must not
// lose the newer state.
func TestMarkUploadedKeepsConcurrentChanges(t *testing.T) {
	database := syncTestDB(t)
	id, err := database.StartMission("Sortie", "Caucasus", SourceLive)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.EndOpenMission(""); err != nil {
		t.Fatal(err)
	}
	missions, err := database.ExportMissions(10)
	if err != nil || len(missions) != 1 {
		t.Fatalf("export = %+v, %v", missions, err)
	}
	exported := missions[0]
	if _, err := database.sql.Exec(`UPDATE missions SET last_activity_at = last_activity_at + 1 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := database.MarkMissionsUploaded(missions); err != nil {
		t.Fatal(err)
	}
	missions, err = database.ExportMissions(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) != 1 || missions[0].LastActivityAt == exported.LastActivityAt {
		t.Fatalf("concurrent change was cleared: %+v", missions)
	}
}
