package db

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"dcsmanager/internal/checklist"
)

// ChecklistPrefs returns one account's favourites and explicit ordering.
func (d *DB) ChecklistPrefs(ownerID int64) ([]checklist.Pref, error) {
	rows, err := d.sql.Query(
		`SELECT uid, favorite, position, updated_at
		 FROM checklist_prefs WHERE owner_id = ?
		 ORDER BY position ASC, updated_at DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]checklist.Pref, 0, 32)
	for rows.Next() {
		var p checklist.Pref
		if err := rows.Scan(&p.UID, &p.Favorite, &p.Position, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SaveChecklistPrefs upserts a batch of preferences in one transaction. The UI
// sends the whole visible order when the player moves a card, which keeps the
// positions dense and avoids one request per row.
func (d *DB) SaveChecklistPrefs(ownerID int64, prefs []checklist.Pref) ([]checklist.Pref, error) {
	if len(prefs) == 0 {
		return d.ChecklistPrefs(ownerID)
	}
	if len(prefs) > 500 {
		return nil, errors.New("too many preferences (500 maximum)")
	}

	tx, err := d.sql.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	for i := range prefs {
		p := prefs[i]
		p.UID = strings.TrimSpace(p.UID)
		if p.UID == "" {
			return nil, errors.New("a preference needs a checklist uid")
		}
		if p.Position < -1 || p.Position > 100000 {
			return nil, errors.New("invalid checklist position")
		}
		if _, err := tx.Exec(
			`INSERT INTO checklist_prefs(owner_id, uid, favorite, position, updated_at)
			 VALUES(?, ?, ?, ?, ?)
			 ON CONFLICT(owner_id, uid) DO UPDATE SET
			   favorite = excluded.favorite,
			   position = excluded.position,
			   updated_at = excluded.updated_at`,
			ownerID, p.UID, boolInt(p.Favorite), p.Position, now,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.ChecklistPrefs(ownerID)
}

// SaveChecklistRunFor appends a finished run. An existing run uid is returned
// unchanged, which makes a retried client request idempotent.
func (d *DB) SaveChecklistRunFor(ownerID int64, admin bool, ownerName string, r checklist.Run) (checklist.Run, error) {
	if err := checklist.NormalizeRun(&r); err != nil {
		return r, err
	}
	existing, err := d.checklistRunByUID(r.RunUID)
	if err == nil {
		if existing.OwnerID != 0 && existing.OwnerID != ownerID && !admin {
			return checklist.Run{}, errors.New("this run belongs to another member")
		}
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}

	r.OwnerID = ownerID
	if ownerName != "" {
		r.OwnerName = ownerName
	}
	revision, err := d.nextSyncRevision()
	if err != nil {
		return r, err
	}
	r.SyncRevision = revision
	if err := d.insertChecklistRun(r, 1); err != nil {
		return r, err
	}
	return d.checklistRunByUID(r.RunUID)
}

// ChecklistRunsFor returns the most recent runs of one checklist, newest first.
// Visibility is checked by the API before this call: a private checklist must
// not reveal somebody else's runs.
func (d *DB) ChecklistRunsFor(checklistUID string, limit int) ([]checklist.Run, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	return d.queryChecklistRuns(
		`SELECT id, run_uid, checklist_uid, COALESCE(owner_id,0), COALESCE(owner_name,''),
		        COALESCE(aircraft,''), checked, total, completed, started_at, finished_at,
		        COALESCE(device,''), COALESCE(deleted_at,0), COALESCE(sync_revision,0)
		 FROM checklist_runs
		 WHERE checklist_uid = ? AND deleted_at IS NULL
		 ORDER BY finished_at DESC, id DESC LIMIT ?`, checklistUID, limit)
}

// LatestChecklistRuns returns the latest run of each checklist visible to an
// account, for the "last execution" badge on the library cards.
func (d *DB) LatestChecklistRuns(ownerID int64, admin bool, limit int) ([]checklist.Run, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	query := `SELECT r.id, r.run_uid, r.checklist_uid, COALESCE(r.owner_id,0),
	                 COALESCE(r.owner_name,''), COALESCE(r.aircraft,''), r.checked, r.total,
	                 r.completed, r.started_at, r.finished_at, COALESCE(r.device,''),
	                 COALESCE(r.deleted_at,0), COALESCE(r.sync_revision,0)
	          FROM checklist_runs r
	          JOIN checklists c ON c.uid = r.checklist_uid
	          WHERE r.deleted_at IS NULL AND c.deleted_at IS NULL`
	args := []any{}
	if ownerID != 0 && !admin {
		query += ` AND (c.visibility = 'squadron' OR c.owner_id = ? OR c.owner_id IS NULL OR c.owner_id = 0)`
		args = append(args, ownerID)
	}
	query += ` ORDER BY r.finished_at DESC, r.id DESC LIMIT ?`
	args = append(args, limit)
	return d.queryChecklistRuns(query, args...)
}

// ExportChecklistRunsForSync returns the local runs that still need a push.
func (d *DB) ExportChecklistRunsForSync(limit int) ([]checklist.Run, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	return d.queryChecklistRuns(
		`SELECT id, run_uid, checklist_uid, COALESCE(owner_id,0), COALESCE(owner_name,''),
		        COALESCE(aircraft,''), checked, total, completed, started_at, finished_at,
		        COALESCE(device,''), COALESCE(deleted_at,0), COALESCE(sync_revision,0)
		 FROM checklist_runs
		 WHERE dirty = 1 AND deleted_at IS NULL
		 ORDER BY finished_at ASC, id ASC LIMIT ?`, limit)
}

// MarkChecklistRunsSynced clears the outbox flag after a successful push. The
// conditional timestamp preserves a run edited while the request was in flight.
func (d *DB) MarkChecklistRunsSynced(runs []checklist.Run) error {
	for _, r := range runs {
		if _, err := d.sql.Exec(
			`UPDATE checklist_runs SET dirty = 0 WHERE run_uid = ? AND finished_at = ?`,
			r.RunUID, r.FinishedAt,
		); err != nil {
			return err
		}
	}
	return nil
}

// ApplySyncedChecklistRun stores a server run on the desktop. Pulled runs are
// read-only copies: dirty is 0 and the local sync revision is reset, so they are
// never pushed back.
func (d *DB) ApplySyncedChecklistRun(r checklist.Run) (bool, error) {
	if err := checklist.NormalizeRun(&r); err != nil {
		return false, err
	}
	if _, err := d.checklistRunByUID(r.RunUID); err == nil {
		return false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	r.SyncRevision = 0
	if err := d.insertChecklistRun(r, 0); err != nil {
		return false, err
	}
	return true, nil
}

// UpsertChecklistRunFromSync applies one pushed run on the server. It returns
// the stored run and whether it was new.
func (d *DB) UpsertChecklistRunFromSync(ownerID int64, admin bool, ownerName string, r checklist.Run) (checklist.Run, bool, error) {
	if err := checklist.NormalizeRun(&r); err != nil {
		return r, false, err
	}
	if existing, err := d.checklistRunByUID(r.RunUID); err == nil {
		if existing.OwnerID != 0 && existing.OwnerID != ownerID && !admin {
			return checklist.Run{}, false, errors.New("this run belongs to another member")
		}
		return existing, false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return r, false, err
	}

	r.OwnerID = ownerID
	if ownerName != "" {
		r.OwnerName = ownerName
	}
	revision, err := d.nextSyncRevision()
	if err != nil {
		return r, false, err
	}
	r.SyncRevision = revision
	if err := d.insertChecklistRun(r, 0); err != nil {
		return r, false, err
	}
	saved, err := d.checklistRunByUID(r.RunUID)
	return saved, true, err
}

// SyncChecklistRuns returns the runs changed after the cursor and visible to
// the account, for the desktop pull.
func (d *DB) SyncChecklistRuns(since int64, ownerID int64, admin bool, limit int) ([]checklist.Run, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	query := `SELECT r.id, r.run_uid, r.checklist_uid, COALESCE(r.owner_id,0),
	                 COALESCE(r.owner_name,''), COALESCE(r.aircraft,''), r.checked, r.total,
	                 r.completed, r.started_at, r.finished_at, COALESCE(r.device,''),
	                 COALESCE(r.deleted_at,0), COALESCE(r.sync_revision,0)
	          FROM checklist_runs r
	          JOIN checklists c ON c.uid = r.checklist_uid
	          WHERE r.sync_revision > ? AND r.deleted_at IS NULL AND c.deleted_at IS NULL`
	args := []any{since}
	if ownerID != 0 && !admin {
		query += ` AND (c.visibility = 'squadron' OR c.owner_id = ? OR c.owner_id IS NULL OR c.owner_id = 0)`
		args = append(args, ownerID)
	}
	query += ` ORDER BY r.sync_revision ASC, r.id ASC LIMIT ?`
	args = append(args, limit)
	return d.queryChecklistRuns(query, args...)
}

func (d *DB) insertChecklistRun(r checklist.Run, dirty int) error {
	result, err := d.sql.Exec(
		`INSERT INTO checklist_runs(run_uid, checklist_uid, owner_id, owner_name, aircraft,
		   checked, total, completed, started_at, finished_at, device, deleted_at,
		   sync_revision, dirty)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.RunUID, r.ChecklistUID, nullID(r.OwnerID), nullStr(r.OwnerName),
		nullStr(r.Aircraft), r.Checked, r.Total, boolInt(r.Completed),
		r.StartedAt, r.FinishedAt, nullStr(r.Device), nullInt(r.DeletedAt),
		r.SyncRevision, dirty,
	)
	if err != nil {
		return err
	}
	r.ID, err = result.LastInsertId()
	return err
}

func (d *DB) checklistRunByUID(runUID string) (checklist.Run, error) {
	return scanChecklistRun(d.sql.QueryRow(
		`SELECT id, run_uid, checklist_uid, COALESCE(owner_id,0), COALESCE(owner_name,''),
		        COALESCE(aircraft,''), checked, total, completed, started_at, finished_at,
		        COALESCE(device,''), COALESCE(deleted_at,0), COALESCE(sync_revision,0)
		 FROM checklist_runs WHERE run_uid = ?`, runUID))
}

func (d *DB) queryChecklistRuns(query string, args ...any) ([]checklist.Run, error) {
	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]checklist.Run, 0, 16)
	for rows.Next() {
		run, err := scanChecklistRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func scanChecklistRun(row interface{ Scan(...any) error }) (checklist.Run, error) {
	var (
		r         checklist.Run
		completed int
	)
	if err := row.Scan(&r.ID, &r.RunUID, &r.ChecklistUID, &r.OwnerID, &r.OwnerName,
		&r.Aircraft, &r.Checked, &r.Total, &completed, &r.StartedAt, &r.FinishedAt,
		&r.Device, &r.DeletedAt, &r.SyncRevision); err != nil {
		return r, err
	}
	r.Completed = completed != 0
	return r, nil
}
