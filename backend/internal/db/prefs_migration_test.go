package db

import (
	"database/sql"
	"path/filepath"
	"testing"

	"dcsmanager/internal/checklist"
)

// A database created by an intermediate 2.2 build already has checklist_prefs
// but not its synchronisation columns. Opening it must add the columns before
// creating the index on sync_revision.
func TestChecklistPrefsMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs-migration.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		CREATE TABLE checklist_prefs (
			owner_id   INTEGER NOT NULL,
			uid        TEXT NOT NULL,
			favorite   INTEGER NOT NULL DEFAULT 0,
			position   INTEGER NOT NULL DEFAULT -1,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY(owner_id, uid)
		);
	`); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	prefs, err := database.SaveChecklistPrefs(0, []checklist.Pref{
		{UID: "cl_migrated", Favorite: true, Position: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(prefs) != 1 || !prefs[0].Dirty || prefs[0].SyncRevision == 0 {
		t.Fatalf("prefs after migration = %+v", prefs)
	}
	if pending, err := database.ExportChecklistPrefsForSync(10); err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
}
