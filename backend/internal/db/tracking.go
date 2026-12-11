package db

import (
	"math"
	"strings"
	"time"

	"dcsmanager/internal/model"
)

// SaveSamples stores a batch of position/telemetry samples in one transaction.
func (d *DB) SaveSamples(missionID int64, samples []model.Sample) error {
	if len(samples) == 0 {
		return nil
	}
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
		INSERT INTO track_positions(mission_id, unit_id, name, type, category, coalition,
			lat, lng, alt, heading, speed, g, ownship, real_ts)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	now := time.Now().UnixMilli()
	var lastTS int64
	for _, s := range samples {
		ts := s.RealTS
		if ts == 0 {
			ts = now
		}
		if ts > lastTS {
			lastTS = ts
		}
		if _, err := stmt.Exec(
			nullInt(missionID), s.UnitID, nullStr(s.Name), nullStr(s.Type),
			nullStr(s.Category), nullStr(s.Coalition),
			s.Lat, s.Lng, s.Alt, s.Heading, s.Speed, s.G, boolInt(s.Ownship), ts,
		); err != nil {
			return err
		}
	}
	if missionID != 0 && lastTS != 0 {
		if _, err := tx.Exec(
			`UPDATE missions SET last_activity_at = ? WHERE id = ? AND last_activity_at < ?`,
			lastTS, missionID, lastTS,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveLoss records a unit that vanished, with its last known position.
func (d *DB) SaveLoss(missionID int64, s model.Sample) error {
	now := time.Now().UnixMilli()
	_, err := d.sql.Exec(`
		INSERT INTO losses(mission_id, unit_id, type, category, coalition, lat, lng, alt, ownship, real_ts)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nullInt(missionID), s.UnitID, nullStr(s.Type), nullStr(s.Category),
		nullStr(s.Coalition), s.Lat, s.Lng, s.Alt, boolInt(s.Ownship),
		now,
	)
	if err == nil {
		_ = d.touchMission(missionID, now)
	}
	return err
}

// MissionTrack returns the decimated replay track of one mission. limit is the
// global point budget across units; each unit gets a share proportional to its
// sample count, with at least two points so a short sortie still appears as a
// line. units optionally restricts the result to the given unit ids.
func (d *DB) MissionTrack(missionID int64, limit int, units []string) (model.MissionTrack, error) {
	var track model.MissionTrack
	track.Units = []model.TrackUnit{}

	mission, err := d.MissionByID(missionID)
	if err != nil {
		return track, err
	}
	track.Mission = mission

	if limit <= 0 {
		limit = 4000
	}
	if limit > 20000 {
		limit = 20000
	}

	type aggregate struct {
		id        string
		name      string
		typ       string
		category  string
		coalition string
		ownship   bool
		count     int64
		from      int64
		to        int64
	}

	query := `SELECT unit_id, COALESCE(MAX(name),''), COALESCE(MAX(type),''),
	                 COALESCE(MAX(category),''), COALESCE(MAX(coalition),''),
	                 MAX(ownship), COUNT(*), MIN(real_ts), MAX(real_ts)
	          FROM track_positions WHERE mission_id = ?`
	args := []any{missionID}
	if len(units) > 0 {
		query += ` AND unit_id IN (` + questionMarks(len(units)) + `)`
		for _, unit := range units {
			args = append(args, unit)
		}
	}
	query += ` GROUP BY unit_id ORDER BY MAX(real_ts) DESC`

	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return track, err
	}
	var aggregates []aggregate
	var totalCount int64
	for rows.Next() {
		var a aggregate
		if err := rows.Scan(&a.id, &a.name, &a.typ, &a.category, &a.coalition,
			&a.ownship, &a.count, &a.from, &a.to); err != nil {
			_ = rows.Close()
			return track, err
		}
		aggregates = append(aggregates, a)
		totalCount += a.count
	}
	if err := rows.Close(); err != nil {
		return track, err
	}
	if err := rows.Err(); err != nil {
		return track, err
	}

	// A mission with more than 200 distinct units is not a replay but a
	// strategic picture; keep the 200 most recently seen and say so.
	if len(aggregates) > 200 {
		aggregates = aggregates[:200]
		track.Truncated = true
	}

	for _, a := range aggregates {
		budget := int64(2)
		if totalCount > 0 {
			budget = int64(math.Round(float64(limit) * float64(a.count) / float64(totalCount)))
			if budget < 2 {
				budget = 2
			}
		}
		step := int64(1)
		if a.count > budget {
			step = (a.count + budget - 1) / budget
			track.Truncated = true
		}

		points, err := d.unitTrackPoints(missionID, a.id, step, a.count)
		if err != nil {
			return track, err
		}
		track.Units = append(track.Units, model.TrackUnit{
			UnitID:    a.id,
			Name:      a.name,
			Type:      a.typ,
			Category:  a.category,
			// Rows written before the export scripts were fixed still carry
			// "Enemies"/"Allies"; normalise on read so old replays render.
			Coalition: model.NormalizeCoalition(a.coalition),
			Ownship:   a.ownship,
			Points:    points,
		})
		if track.From == 0 || a.from < track.From {
			track.From = a.from
		}
		if a.to > track.To {
			track.To = a.to
		}
	}

	losses, err := d.sql.Query(
		`SELECT unit_id, COALESCE(type,''), COALESCE(coalition,''), lat, lng,
		        COALESCE(alt,0), real_ts
		 FROM losses WHERE mission_id = ? ORDER BY real_ts ASC`, missionID)
	if err != nil {
		return track, err
	}
	for losses.Next() {
		var loss model.TrackLoss
		if err := losses.Scan(&loss.UnitID, &loss.Type, &loss.Coalition,
			&loss.Lat, &loss.Lng, &loss.Alt, &loss.TS); err != nil {
			_ = losses.Close()
			return track, err
		}
		loss.Coalition = model.NormalizeCoalition(loss.Coalition)
		track.Losses = append(track.Losses, loss)
		if track.From == 0 || loss.TS < track.From {
			track.From = loss.TS
		}
		if loss.TS > track.To {
			track.To = loss.TS
		}
	}
	if err := losses.Close(); err != nil {
		return track, err
	}
	if err := losses.Err(); err != nil {
		return track, err
	}

	if track.From == 0 {
		track.From = mission.StartedAt
	}
	if track.To == 0 {
		track.To = mission.EndedAt
		if track.To == 0 {
			track.To = track.From
		}
	}
	return track, nil
}

// unitTrackPoints reads one unit's samples with a row-number decimation. The
// first and last samples are always kept so the track reaches the unit's last
// known position.
func (d *DB) unitTrackPoints(missionID int64, unitID string, step, count int64) ([]model.TrackPoint, error) {
	rows, err := d.sql.Query(
		`SELECT ts, lat, lng, alt, heading FROM (
		   SELECT real_ts AS ts, lat, lng, COALESCE(alt,0) AS alt,
		          COALESCE(heading,0) AS heading,
		          ROW_NUMBER() OVER (ORDER BY real_ts ASC, id ASC) AS rn
		   FROM track_positions WHERE mission_id = ? AND unit_id = ?
		 ) WHERE (rn - 1) % ? = 0 OR rn = ?
		 ORDER BY ts ASC`, missionID, unitID, step, count)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.TrackPoint, 0, 64)
	for rows.Next() {
		var p model.TrackPoint
		if err := rows.Scan(&p.TS, &p.Lat, &p.Lng, &p.Alt, &p.Heading); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func questionMarks(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// PruneTracking deletes tracking data older than the given age, to keep the
// database bounded on long-running servers.
func (d *DB) PruneTracking(olderThan time.Duration) (int64, error) {
	cutoff := time.Now().Add(-olderThan).UnixMilli()
	var total int64
	for _, table := range []string{"track_positions", "losses"} {
		res, err := d.sql.Exec(`DELETE FROM `+table+` WHERE real_ts <= ?`, cutoff)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
