package db

import (
	"time"

	"dcsmanager/internal/model"
)

// LandingFilter selects touchdown scores for the API.
type LandingFilter struct {
	Aircraft string
	Pilot    string
	Airfield string
	From     int64
	Before   int64
	Limit    int
}

// SaveLanding inserts one touchdown. A repeated uid returns the stored row and
// created=false, so the caller can skip notifications.
func (d *DB) SaveLanding(l model.Landing) (model.Landing, bool, error) {
	now := time.Now().UnixMilli()
	if l.RealTS <= 0 {
		l.RealTS = now
	}
	if l.CreatedAt <= 0 {
		l.CreatedAt = now
	}
	result, err := d.sql.Exec(
		`INSERT INTO landing_scores(uid, mission_id, session_uid, aircraft, pilot_name,
		   callsign, airfield, runway, sink_mps, sink_fpm, roll_deg, pitch_deg, speed_mps,
		   score, grade, bounced, training, real_ts, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(uid) DO NOTHING`,
		l.UID, nullInt(l.MissionID), l.SessionUID, l.Aircraft, l.PilotName,
		l.Callsign, l.Airfield, l.Runway, l.SinkMps, l.SinkFpm, l.RollDeg,
		l.PitchDeg, l.SpeedMps, l.Score, l.Grade, boolInt(l.Bounced), boolInt(l.Training),
		l.RealTS, l.CreatedAt,
	)
	if err != nil {
		return l, false, err
	}
	created, err := result.RowsAffected()
	if err != nil {
		return l, false, err
	}
	saved, err := d.LandingByUID(l.UID)
	return saved, created > 0, err
}

// LandingByUID returns one touchdown, or sql.ErrNoRows.
func (d *DB) LandingByUID(uid string) (model.Landing, error) {
	return scanLanding(d.sql.QueryRow(landingSelect+` WHERE uid = ?`, uid))
}

// Landings lists touchdowns newest first.
func (d *DB) Landings(filter LandingFilter) ([]model.Landing, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 2000 {
		limit = 2000
	}
	query := landingSelect + ` WHERE session_uid NOT LIKE 'sim-%'`
	args := []any{}
	if filter.Aircraft != "" {
		query += ` AND aircraft = ?`
		args = append(args, filter.Aircraft)
	}
	if filter.Pilot != "" {
		query += ` AND pilot_name COLLATE NOCASE = ?`
		args = append(args, filter.Pilot)
	}
	if filter.Airfield != "" {
		query += ` AND airfield COLLATE NOCASE = ?`
		args = append(args, filter.Airfield)
	}
	if filter.From > 0 {
		query += ` AND real_ts >= ?`
		args = append(args, filter.From)
	}
	if filter.Before > 0 {
		query += ` AND real_ts < ?`
		args = append(args, filter.Before)
	}
	query += ` ORDER BY real_ts DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Landing, 0)
	for rows.Next() {
		l, err := scanLanding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// LatestLanding returns the newest touchdown, or sql.ErrNoRows.
func (d *DB) LatestLanding() (model.Landing, error) {
	return scanLanding(d.sql.QueryRow(landingSelect + ` WHERE session_uid NOT LIKE 'sim-%' ORDER BY real_ts DESC, id DESC LIMIT 1`))
}

// PurgeSimulatedLandings removes touchdown rows created by the Auto-test.
func (d *DB) PurgeSimulatedLandings() (int64, error) {
	result, err := d.sql.Exec(`DELETE FROM landing_scores WHERE session_uid LIKE 'sim-%'`)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

const landingSelect = `SELECT id, uid, COALESCE(mission_id,0), session_uid, aircraft,
	pilot_name, callsign, airfield, runway, sink_mps, sink_fpm, roll_deg, pitch_deg,
	speed_mps, score, grade, bounced, training, real_ts, created_at FROM landing_scores`

func scanLanding(row interface{ Scan(...any) error }) (model.Landing, error) {
	var l model.Landing
	err := row.Scan(&l.ID, &l.UID, &l.MissionID, &l.SessionUID, &l.Aircraft,
		&l.PilotName, &l.Callsign, &l.Airfield, &l.Runway, &l.SinkMps, &l.SinkFpm,
		&l.RollDeg, &l.PitchDeg, &l.SpeedMps, &l.Score, &l.Grade, &l.Bounced,
		&l.Training, &l.RealTS, &l.CreatedAt)
	return l, err
}
