package db

import (
	"database/sql"
	"errors"
	"time"

	"dcsmanager/internal/checklist"
)

// ChecklistPrefs returns one account's favourites and explicit ordering.
func (d *DB) ChecklistPrefs(ownerID int64) ([]checklist.Pref, error) {
	rows, err := d.sql.Query(
		`SELECT uid, favorite, position, updated_at, dirty, sync_revision
		 FROM checklist_prefs WHERE owner_id = ?
		 ORDER BY position ASC, updated_at DESC, uid ASC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]checklist.Pref, 0, 32)
	for rows.Next() {
		p, err := scanChecklistPref(rows)
		if err != nil {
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
	revision, err := d.nextSyncRevision()
	if err != nil {
		return nil, err
	}

	tx, err := d.sql.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	for i := range prefs {
		p := prefs[i]
		if err := checklist.NormalizePref(&p); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(
			`INSERT INTO checklist_prefs(owner_id, uid, favorite, position, updated_at, dirty, sync_revision)
			 VALUES(?, ?, ?, ?, ?, 1, ?)
			 ON CONFLICT(owner_id, uid) DO UPDATE SET
			   favorite = excluded.favorite,
			   position = excluded.position,
			   updated_at = excluded.updated_at,
			   dirty = 1,
			   sync_revision = excluded.sync_revision`,
			ownerID, p.UID, boolInt(p.Favorite), p.Position, now, revision,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.ChecklistPrefs(ownerID)
}

// ExportChecklistPrefsForSync returns the desktop preferences that still need a
// push. Preferences pulled from the server are stored clean.
func (d *DB) ExportChecklistPrefsForSync(limit int) ([]checklist.Pref, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := d.sql.Query(
		`SELECT uid, favorite, position, updated_at, dirty, sync_revision
		 FROM checklist_prefs WHERE dirty = 1
		 ORDER BY updated_at ASC, uid ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]checklist.Pref, 0, 16)
	for rows.Next() {
		p, err := scanChecklistPref(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MarkChecklistPrefsSynced clears the outbox flag after a successful push.
func (d *DB) MarkChecklistPrefsSynced(prefs []checklist.Pref) error {
	for _, p := range prefs {
		if _, err := d.sql.Exec(
			`UPDATE checklist_prefs SET dirty = 0
			 WHERE owner_id = 0 AND uid = ? AND updated_at = ?`,
			p.UID, p.UpdatedAt,
		); err != nil {
			return err
		}
	}
	return nil
}

// ApplySyncedChecklistPref applies a server preference to the desktop with
// last-write-wins. Pulled preferences stay clean and have no local revision.
func (d *DB) ApplySyncedChecklistPref(p checklist.Pref) (bool, error) {
	if err := checklist.NormalizePref(&p); err != nil {
		return false, err
	}
	if p.UpdatedAt <= 0 {
		p.UpdatedAt = time.Now().UnixMilli()
	}
	existing, err := d.checklistPref(0, p.UID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return true, d.insertChecklistPref(0, p, 0, 0)
	case err != nil:
		return false, err
	}
	if p.UpdatedAt <= existing.UpdatedAt {
		return false, nil
	}
	_, err = d.sql.Exec(
		`UPDATE checklist_prefs SET favorite = ?, position = ?, updated_at = ?,
		   dirty = 0, sync_revision = 0
		 WHERE owner_id = 0 AND uid = ?`,
		boolInt(p.Favorite), p.Position, p.UpdatedAt, p.UID,
	)
	return err == nil, err
}

// UpsertChecklistPrefFromSync applies one pushed preference on the server.
func (d *DB) UpsertChecklistPrefFromSync(ownerID int64, p checklist.Pref) (checklist.Pref, bool, error) {
	if err := checklist.NormalizePref(&p); err != nil {
		return p, false, err
	}
	if p.UpdatedAt <= 0 {
		p.UpdatedAt = time.Now().UnixMilli()
	}
	existing, err := d.checklistPref(ownerID, p.UID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		revision, revErr := d.nextSyncRevision()
		if revErr != nil {
			return p, false, revErr
		}
		if err := d.insertChecklistPref(ownerID, p, 0, revision); err != nil {
			return p, false, err
		}
		saved, err := d.checklistPref(ownerID, p.UID)
		return saved, true, err
	case err != nil:
		return p, false, err
	}
	if p.UpdatedAt <= existing.UpdatedAt {
		return existing, false, nil
	}
	revision, err := d.nextSyncRevision()
	if err != nil {
		return p, false, err
	}
	if _, err := d.sql.Exec(
		`UPDATE checklist_prefs SET favorite = ?, position = ?, updated_at = ?,
		   dirty = 0, sync_revision = ?
		 WHERE owner_id = ? AND uid = ?`,
		boolInt(p.Favorite), p.Position, p.UpdatedAt, revision, ownerID, p.UID,
	); err != nil {
		return p, false, err
	}
	saved, err := d.checklistPref(ownerID, p.UID)
	return saved, true, err
}

// SyncChecklistPrefs returns the account's preferences changed after the cursor.
func (d *DB) SyncChecklistPrefs(since int64, ownerID int64, limit int) ([]checklist.Pref, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := d.sql.Query(
		`SELECT uid, favorite, position, updated_at, dirty, sync_revision
		 FROM checklist_prefs WHERE owner_id = ? AND sync_revision > ?
		 ORDER BY sync_revision ASC, uid ASC LIMIT ?`,
		ownerID, since, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]checklist.Pref, 0, 16)
	for rows.Next() {
		p, err := scanChecklistPref(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) checklistPref(ownerID int64, uid string) (checklist.Pref, error) {
	return scanChecklistPref(d.sql.QueryRow(
		`SELECT uid, favorite, position, updated_at, dirty, sync_revision
		 FROM checklist_prefs WHERE owner_id = ? AND uid = ?`, ownerID, uid))
}

func (d *DB) insertChecklistPref(ownerID int64, p checklist.Pref, dirty int, revision int64) error {
	_, err := d.sql.Exec(
		`INSERT INTO checklist_prefs(owner_id, uid, favorite, position, updated_at, dirty, sync_revision)
		 VALUES(?, ?, ?, ?, ?, ?, ?)`,
		ownerID, p.UID, boolInt(p.Favorite), p.Position, p.UpdatedAt, dirty, revision,
	)
	return err
}

func scanChecklistPref(row interface{ Scan(...any) error }) (checklist.Pref, error) {
	var p checklist.Pref
	if err := row.Scan(&p.UID, &p.Favorite, &p.Position, &p.UpdatedAt,
		&p.Dirty, &p.SyncRevision); err != nil {
		return p, err
	}
	return p, nil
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
