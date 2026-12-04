package db

import (
	"path/filepath"
	"testing"
	"time"

	"dcsmanager/internal/checklist"
)

func runDB(t *testing.T) *DB {
	t.Helper()
	database, err := Open(filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func savedChecklist(t *testing.T, database *DB, name string) checklist.Checklist {
	t.Helper()
	saved, err := database.SaveChecklist(checklist.Checklist{
		Name:  name,
		Phase: "prestart",
		Items: []checklist.Item{{Text: "Battery", Response: "ON"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestChecklistPrefs(t *testing.T) {
	database := runDB(t)
	checklistA := savedChecklist(t, database, "A")
	checklistB := savedChecklist(t, database, "B")

	prefs, err := database.SaveChecklistPrefs(0, []checklist.Pref{
		{UID: checklistA.UID, Favorite: true, Position: 1},
		{UID: checklistB.UID, Favorite: false, Position: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(prefs) != 2 || prefs[0].UID != checklistB.UID || prefs[0].Position != 0 {
		t.Fatalf("prefs = %+v", prefs)
	}
	if !prefs[1].Favorite || prefs[1].UID != checklistA.UID {
		t.Fatalf("prefs = %+v", prefs)
	}

	// The batch upsert updates in place instead of duplicating rows.
	prefs, err = database.SaveChecklistPrefs(0, []checklist.Pref{
		{UID: checklistA.UID, Favorite: false, Position: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(prefs) != 2 {
		t.Fatalf("prefs after update = %+v", prefs)
	}
	// A and B may share the same millisecond and position: select by uid rather
	// than relying on the tie order.
	byUID := map[string]checklist.Pref{}
	for _, pref := range prefs {
		byUID[pref.UID] = pref
	}
	if byUID[checklistA.UID].Favorite || byUID[checklistA.UID].Position != 0 {
		t.Fatalf("prefs after update = %+v", prefs)
	}
}

func TestChecklistPrefSync(t *testing.T) {
	database := runDB(t)
	saved := savedChecklist(t, database, "Synced prefs")

	prefs, err := database.SaveChecklistPrefs(0, []checklist.Pref{
		{UID: saved.UID, Favorite: true, Position: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(prefs) != 1 || !prefs[0].Dirty || prefs[0].SyncRevision == 0 {
		t.Fatalf("local prefs = %+v", prefs)
	}
	pending, err := database.ExportChecklistPrefsForSync(10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if err := database.MarkChecklistPrefsSynced(pending); err != nil {
		t.Fatal(err)
	}
	pending, err = database.ExportChecklistPrefsForSync(10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("after mark pending = %+v, %v", pending, err)
	}

	serverTime := time.Now().UnixMilli() + 1000
	remote, created, err := database.UpsertChecklistPrefFromSync(7, checklist.Pref{
		UID: saved.UID, Favorite: false, Position: 3, UpdatedAt: serverTime,
	})
	if err != nil || !created || remote.Favorite || remote.Position != 3 {
		t.Fatalf("remote = %+v created=%v err=%v", remote, created, err)
	}
	pulled, err := database.SyncChecklistPrefs(0, 7, 10)
	if err != nil || len(pulled) != 1 || pulled[0].Position != 3 {
		t.Fatalf("pulled = %+v, %v", pulled, err)
	}
	if _, created, err := database.UpsertChecklistPrefFromSync(7, checklist.Pref{
		UID: saved.UID, Favorite: true, Position: 1, UpdatedAt: serverTime - 1,
	}); err != nil || created {
		t.Fatalf("older upsert created=%v err=%v", created, err)
	}

	// A newer server pref overwrites the clean desktop value.
	applied, err := database.ApplySyncedChecklistPref(checklist.Pref{
		UID: saved.UID, Favorite: false, Position: 3, UpdatedAt: serverTime + 1000,
	})
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	local, err := database.ChecklistPrefs(0)
	if err != nil || len(local) != 1 || local[0].Favorite || local[0].Dirty {
		t.Fatalf("local = %+v, %v", local, err)
	}
}

func TestChecklistRunLifecycle(t *testing.T) {
	database := runDB(t)
	saved := savedChecklist(t, database, "Before start")

	run := checklist.Run{
		RunUID:       "run_test_1",
		ChecklistUID: saved.UID,
		Aircraft:     "F-16C_50",
		Checked:      1,
		Total:        2,
		Completed:    false,
		StartedAt:    1000,
		FinishedAt:   2000,
		Device:       "desktop",
	}
	stored, err := database.SaveChecklistRunFor(0, true, "", run)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ID == 0 || stored.RunUID != run.RunUID || stored.SyncRevision == 0 {
		t.Fatalf("stored = %+v", stored)
	}

	// A retried request is idempotent.
	again, err := database.SaveChecklistRunFor(0, true, "", run)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != stored.ID {
		t.Fatalf("retry created %d, want %d", again.ID, stored.ID)
	}

	runs, err := database.ChecklistRunsFor(saved.UID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Checked != 1 || runs[0].Total != 2 {
		t.Fatalf("runs = %+v", runs)
	}

	latest, err := database.LatestChecklistRuns(0, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(latest) != 1 || latest[0].ChecklistUID != saved.UID {
		t.Fatalf("latest = %+v", latest)
	}

	pending, err := database.ExportChecklistRunsForSync(10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if err := database.MarkChecklistRunsSynced(pending); err != nil {
		t.Fatal(err)
	}
	pending, err = database.ExportChecklistRunsForSync(10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("after mark pending = %+v, %v", pending, err)
	}
}

func TestChecklistRunSync(t *testing.T) {
	database := runDB(t)
	saved := savedChecklist(t, database, "Shared")
	// A server-side checklist is owned by the account that pushed it.
	if _, err := database.SaveChecklistFor(7, checklist.Checklist{
		UID: saved.UID, Name: saved.Name, Phase: saved.Phase, Visibility: "squadron",
		Items: saved.Items,
	}); err != nil {
		t.Fatal(err)
	}

	run := checklist.Run{
		RunUID:       "run_remote_1",
		ChecklistUID: saved.UID,
		Checked:      2,
		Total:        2,
		Completed:    true,
		StartedAt:    1000,
		FinishedAt:   3000,
	}
	stored, created, err := database.UpsertChecklistRunFromSync(7, false, "Alice", run)
	if err != nil {
		t.Fatal(err)
	}
	if !created || stored.OwnerName != "Alice" || stored.OwnerID != 7 {
		t.Fatalf("stored = %+v created=%v", stored, created)
	}

	// Replaying the same push does not duplicate the run.
	_, created, err = database.UpsertChecklistRunFromSync(7, false, "Alice", run)
	if err != nil || created {
		t.Fatalf("replayed push created=%v, %v", created, err)
	}

	pulled, err := database.SyncChecklistRuns(0, 7, false, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulled) != 1 || pulled[0].RunUID != run.RunUID || pulled[0].OwnerName != "Alice" {
		t.Fatalf("pulled = %+v", pulled)
	}

	// A clean desktop copy is never sent back.
	if ok, err := database.ApplySyncedChecklistRun(pulled[0]); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("the run was already present and should not be inserted twice")
	}
	remote := pulled[0]
	remote.RunUID = "run_remote_2"
	remote.FinishedAt = 4000
	if ok, err := database.ApplySyncedChecklistRun(remote); err != nil || !ok {
		t.Fatalf("apply new run = %v, %v", ok, err)
	}
	pending, err := database.ExportChecklistRunsForSync(10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pulled runs must stay clean: %+v, %v", pending, err)
	}
}

func TestChecklistRunOwnership(t *testing.T) {
	database := runDB(t)
	saved := savedChecklist(t, database, "Private")
	run := checklist.Run{RunUID: "run_owned", ChecklistUID: saved.UID, Total: 1, StartedAt: 1, FinishedAt: 1}
	if _, err := database.SaveChecklistRunFor(3, false, "Alice", run); err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveChecklistRunFor(4, false, "Bob", run); err == nil {
		t.Fatal("another member must not be able to overwrite the run")
	}
}
