package db

import (
	"math"
	"time"

	"dcsmanager/internal/model"
)

// RangeFilter selects passes for the API and the statistics service.
type RangeFilter struct {
	SessionID  int64
	SessionUID string
	SessionIDs []int64
	Aircraft   string
	WeaponKind string
	Pilot      string
	From       int64
	Before     int64
	Limit      int
}

// SaveRangeSession upserts one session by uid. Repeated passes keep the
// earliest start and the latest end.
func (d *DB) SaveRangeSession(s model.RangeSession) (model.RangeSession, error) {
	now := time.Now().UnixMilli()
	if s.StartedAt <= 0 {
		s.StartedAt = now
	}
	if s.CreatedAt <= 0 {
		s.CreatedAt = now
	}
	s.UpdatedAt = now

	_, err := d.sql.Exec(
		`INSERT INTO range_sessions(uid, mission_id, name, theatre, aircraft, pilot_name, callsign, training, source,
		   started_at, ended_at, notes, owner_id, client_id, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(uid) DO UPDATE SET
		   mission_id = COALESCE(excluded.mission_id, range_sessions.mission_id),
		   name = CASE WHEN excluded.name = '' THEN range_sessions.name ELSE excluded.name END,
		   theatre = CASE WHEN excluded.theatre = '' THEN range_sessions.theatre ELSE excluded.theatre END,
		   aircraft = CASE WHEN excluded.aircraft = '' THEN range_sessions.aircraft ELSE excluded.aircraft END,
		   pilot_name = CASE WHEN excluded.pilot_name = '' THEN range_sessions.pilot_name ELSE excluded.pilot_name END,
		   callsign = CASE WHEN excluded.callsign = '' THEN range_sessions.callsign ELSE excluded.callsign END,
		   training = CASE WHEN excluded.training <> 0 THEN 1 ELSE range_sessions.training END,
		   source = CASE WHEN excluded.source = '' THEN range_sessions.source ELSE excluded.source END,
		   started_at = CASE WHEN range_sessions.started_at = 0 OR excluded.started_at < range_sessions.started_at
		                     THEN excluded.started_at ELSE range_sessions.started_at END,
		   ended_at = CASE WHEN COALESCE(excluded.ended_at,0) > 0
		                   THEN MAX(COALESCE(range_sessions.ended_at,0), excluded.ended_at)
		                   ELSE range_sessions.ended_at END,
		   notes = CASE WHEN excluded.notes = '' THEN range_sessions.notes ELSE excluded.notes END,
		   owner_id = CASE WHEN range_sessions.owner_id IS NULL OR range_sessions.owner_id = 0
		                   THEN excluded.owner_id ELSE range_sessions.owner_id END,
		   client_id = CASE WHEN excluded.client_id = '' THEN range_sessions.client_id ELSE excluded.client_id END,
		   updated_at = excluded.updated_at`,
		s.UID, nullInt(s.MissionID), s.Name, s.Theatre, s.Aircraft,
		s.PilotName, s.Callsign, boolInt(s.Training), s.Source, s.StartedAt, nullInt(s.EndedAt), s.Notes,
		nullID(s.OwnerID), s.ClientID, s.CreatedAt, s.UpdatedAt,
	)
	if err != nil {
		return s, err
	}
	return d.RangeSessionByUID(s.UID)
}

// RangeSessionByUID returns one session, or sql.ErrNoRows.
func (d *DB) RangeSessionByUID(uid string) (model.RangeSession, error) {
	return scanRangeSession(d.sql.QueryRow(
		`SELECT id, uid, COALESCE(mission_id,0), COALESCE(name,''), COALESCE(theatre,''),
		        COALESCE(aircraft,''), COALESCE(pilot_name,''), COALESCE(callsign,''), COALESCE(training,0), COALESCE(source,'moose'),
		        started_at, COALESCE(ended_at,0),
		        COALESCE(notes,''), COALESCE(owner_id,0), COALESCE(client_id,''),
		        created_at, updated_at
		 FROM range_sessions WHERE uid = ? AND deleted_at IS NULL`, uid))
}

// RangeSessions lists recent sessions with their pass count.
func (d *DB) RangeSessions(limit, offset int) ([]model.RangeSession, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := d.sql.Query(
		`SELECT s.id, s.uid, COALESCE(s.mission_id,0), COALESCE(s.name,''), COALESCE(s.theatre,''),
		        COALESCE(s.aircraft,''), COALESCE(s.pilot_name,''), COALESCE(s.callsign,''), COALESCE(s.training,0), COALESCE(s.source,'moose'),
		        s.started_at, COALESCE(s.ended_at,0),
		        COALESCE(s.notes,''), COALESCE(s.owner_id,0), COALESCE(s.client_id,''),
		        s.created_at, s.updated_at, COUNT(p.id)
		 FROM range_sessions s
		 LEFT JOIN range_passes p ON p.session_id = s.id
		 WHERE s.deleted_at IS NULL AND s.uid NOT LIKE 'sim-%'
		 GROUP BY s.id
		 ORDER BY s.started_at DESC, s.id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.RangeSession
	for rows.Next() {
		var s model.RangeSession
		if err := rows.Scan(&s.ID, &s.UID, &s.MissionID, &s.Name, &s.Theatre, &s.Aircraft,
			&s.PilotName, &s.Callsign, &s.Training, &s.Source, &s.StartedAt, &s.EndedAt, &s.Notes, &s.OwnerID, &s.ClientID,
			&s.CreatedAt, &s.UpdatedAt, &s.PassCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SaveRangePass inserts one pass. A zero seq is assigned the next free number;
// an existing (session, seq) is returned unchanged, making retries safe.
func (d *DB) SaveRangePass(sessionID int64, pass model.RangePass) (model.RangePass, error) {
	now := time.Now().UnixMilli()
	if pass.RealTS <= 0 {
		pass.RealTS = now
	}
	if pass.CreatedAt <= 0 {
		pass.CreatedAt = now
	}
	if pass.Seq <= 0 {
		if err := d.sql.QueryRow(
			`SELECT COALESCE(MAX(seq),0) + 1 FROM range_passes WHERE session_id = ?`,
			sessionID,
		).Scan(&pass.Seq); err != nil {
			return pass, err
		}
	}
	_, err := d.sql.Exec(
		`INSERT INTO range_passes(session_id, seq, weapon_kind, weapon_name, aircraft, pilot_name,
		   callsign, range_name, target_name, target_lat, target_lng, impact_lat, impact_lng,
		   distance_m, bearing_deg, heading_deg, dive_angle_deg, alt_release_m, ias_release_ms, slant_range_m, roll_deg, target_health_start, target_health_end,
		   quality, rounds_fired, rounds_hit, hit_pct, valid,
		   ai_comment, ai_model, ai_tokens_in, ai_tokens_out, ai_latency_ms, ai_error,
		   mission_time_s, real_ts, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(session_id, seq) DO NOTHING`,
		sessionID, pass.Seq, pass.WeaponKind, pass.WeaponName, pass.Aircraft,
		pass.PilotName, pass.Callsign, pass.RangeName, pass.TargetName,
		pass.TargetLat, pass.TargetLng, pass.ImpactLat, pass.ImpactLng,
		pass.DistanceM, pass.BearingDeg, pass.HeadingDeg, pass.DiveAngleDeg,
		pass.AltReleaseM, pass.IASReleaseMs, pass.SlantRangeM, pass.RollDeg, pass.TargetHealthStart, pass.TargetHealthEnd, pass.Quality,
		pass.RoundsFired, pass.RoundsHit, pass.HitPct, boolInt(pass.Valid),
		pass.AIComment, pass.AIModel, pass.AITokensIn, pass.AITokensOut, pass.AILatencyMs, pass.AIError,
		pass.MissionTimeS, pass.RealTS, pass.CreatedAt,
	)
	if err != nil {
		return pass, err
	}
	return d.rangePassBySeq(sessionID, pass.Seq)
}

// RangePasses lists passes matching the filter, newest first.
func (d *DB) RangePasses(filter RangeFilter) ([]model.RangePass, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 5000 {
		limit = 2000
	}
	query := `SELECT p.id, p.session_id, p.seq, p.weapon_kind, COALESCE(p.weapon_name,''),
	                 COALESCE(p.aircraft,''), COALESCE(p.pilot_name,''), COALESCE(p.callsign,''),
	                 COALESCE(p.range_name,''), COALESCE(p.target_name,''),
	                 p.target_lat, p.target_lng, p.impact_lat, p.impact_lng,
	                 p.distance_m, p.bearing_deg, p.heading_deg, p.dive_angle_deg,
	                 p.alt_release_m, p.ias_release_ms, p.slant_range_m, p.roll_deg, p.target_health_start, p.target_health_end, COALESCE(p.quality,''),
	                 p.rounds_fired, p.rounds_hit, p.hit_pct, p.valid,
	                 COALESCE(p.ai_comment,''), COALESCE(p.ai_model,''),
	                 p.ai_tokens_in, p.ai_tokens_out, p.ai_latency_ms, COALESCE(p.ai_error,''),
	                 p.mission_time_s, p.real_ts, p.created_at
	          FROM range_passes p JOIN range_sessions s ON s.id = p.session_id
	          WHERE s.deleted_at IS NULL AND s.uid NOT LIKE 'sim-%'`
	args := []any{}
	if filter.SessionID > 0 {
		query += ` AND p.session_id = ?`
		args = append(args, filter.SessionID)
	}
	if len(filter.SessionIDs) > 0 {
		query += ` AND p.session_id IN (` + questionMarks(len(filter.SessionIDs)) + `)`
		for _, id := range filter.SessionIDs {
			args = append(args, id)
		}
	}
	if filter.SessionUID != "" {
		query += ` AND s.uid = ?`
		args = append(args, filter.SessionUID)
	}
	if filter.Aircraft != "" {
		query += ` AND p.aircraft = ?`
		args = append(args, filter.Aircraft)
	}
	if filter.WeaponKind != "" {
		query += ` AND p.weapon_kind = ?`
		args = append(args, filter.WeaponKind)
	}
	if filter.Pilot != "" {
		query += ` AND p.pilot_name = ?`
		args = append(args, filter.Pilot)
	}
	if filter.From > 0 {
		query += ` AND p.real_ts >= ?`
		args = append(args, filter.From)
	}
	if filter.Before > 0 {
		query += ` AND p.real_ts < ?`
		args = append(args, filter.Before)
	}
	query += ` ORDER BY p.real_ts DESC, p.id DESC LIMIT ?`
	args = append(args, limit)
	return d.queryRangePasses(query, args...)
}

// RangePassesForSession is the session detail query, oldest first.
func (d *DB) RangePassesForSession(sessionID int64, limit int) ([]model.RangePass, error) {
	if limit <= 0 || limit > 2000 {
		limit = 1000
	}
	return d.queryRangePasses(
		`SELECT p.id, p.session_id, p.seq, p.weapon_kind, COALESCE(p.weapon_name,''),
		        COALESCE(p.aircraft,''), COALESCE(p.pilot_name,''), COALESCE(p.callsign,''),
		        COALESCE(p.range_name,''), COALESCE(p.target_name,''),
		        p.target_lat, p.target_lng, p.impact_lat, p.impact_lng,
		        p.distance_m, p.bearing_deg, p.heading_deg, p.dive_angle_deg,
		        p.alt_release_m, p.ias_release_ms, p.slant_range_m, p.roll_deg, p.target_health_start, p.target_health_end, COALESCE(p.quality,''),
		        p.rounds_fired, p.rounds_hit, p.hit_pct, p.valid,
		        COALESCE(p.ai_comment,''), COALESCE(p.ai_model,''),
		        p.ai_tokens_in, p.ai_tokens_out, p.ai_latency_ms, COALESCE(p.ai_error,''),
		        p.mission_time_s, p.real_ts, p.created_at
		 FROM range_passes p WHERE p.session_id = ?
		 ORDER BY p.seq ASC, p.id ASC LIMIT ?`, sessionID, limit)
}

func (d *DB) rangePassBySeq(sessionID int64, seq int) (model.RangePass, error) {
	return scanRangePass(d.sql.QueryRow(
		`SELECT p.id, p.session_id, p.seq, p.weapon_kind, COALESCE(p.weapon_name,''),
		        COALESCE(p.aircraft,''), COALESCE(p.pilot_name,''), COALESCE(p.callsign,''),
		        COALESCE(p.range_name,''), COALESCE(p.target_name,''),
		        p.target_lat, p.target_lng, p.impact_lat, p.impact_lng,
		        p.distance_m, p.bearing_deg, p.heading_deg, p.dive_angle_deg,
		        p.alt_release_m, p.ias_release_ms, p.slant_range_m, p.roll_deg, p.target_health_start, p.target_health_end, COALESCE(p.quality,''),
		        p.rounds_fired, p.rounds_hit, p.hit_pct, p.valid,
		        COALESCE(p.ai_comment,''), COALESCE(p.ai_model,''),
		        p.ai_tokens_in, p.ai_tokens_out, p.ai_latency_ms, COALESCE(p.ai_error,''),
		        p.mission_time_s, p.real_ts, p.created_at
		 FROM range_passes p WHERE p.session_id = ? AND p.seq = ?`, sessionID, seq))
}

// PurgeSimulatedRangeSessions removes every Auto-test session and its
// dependent rows. Simulated sessions are useful only to the /simulate response;
// they must not accumulate in the real training history.
func (d *DB) PurgeSimulatedRangeSessions() (PurgeRangeResult, error) {
	tx, err := d.sql.Begin()
	if err != nil {
		return PurgeRangeResult{}, err
	}
	defer tx.Rollback()

	var result PurgeRangeResult
	deleteCalls, err := tx.Exec(
		`DELETE FROM range_ai_calls WHERE pass_id IN (
		   SELECT p.id FROM range_passes p
		   JOIN range_sessions s ON s.id = p.session_id
		   WHERE s.uid LIKE 'sim-%')`)
	if err != nil {
		return result, err
	}
	result.AICalls, _ = deleteCalls.RowsAffected()

	deletePasses, err := tx.Exec(
		`DELETE FROM range_passes WHERE session_id IN (
		   SELECT id FROM range_sessions WHERE uid LIKE 'sim-%')`)
	if err != nil {
		return result, err
	}
	result.Passes, _ = deletePasses.RowsAffected()

	deleteSessions, err := tx.Exec(`DELETE FROM range_sessions WHERE uid LIKE 'sim-%'`)
	if err != nil {
		return result, err
	}
	result.Sessions, _ = deleteSessions.RowsAffected()

	if err := tx.Commit(); err != nil {
		return result, err
	}
	return result, nil
}

// PurgeRangeResult reports how many rows an Auto-test purge removed.
type PurgeRangeResult struct {
	Sessions int64 `json:"sessions"`
	Passes   int64 `json:"passes"`
	AICalls  int64 `json:"aiCalls"`
}

// LatestRangeSession returns the most recently started session.
func (d *DB) LatestRangeSession() (model.RangeSession, error) {
	return scanRangeSession(d.sql.QueryRow(
		`SELECT id, uid, COALESCE(mission_id,0), COALESCE(name,''), COALESCE(theatre,''),
		        COALESCE(aircraft,''), COALESCE(pilot_name,''), COALESCE(callsign,''), COALESCE(training,0), COALESCE(source,'moose'),
		        started_at, COALESCE(ended_at,0),
		        COALESCE(notes,''), COALESCE(owner_id,0), COALESCE(client_id,''),
		        created_at, updated_at
		 FROM range_sessions WHERE deleted_at IS NULL AND uid NOT LIKE 'sim-%'
		 ORDER BY started_at DESC, id DESC LIMIT 1`))
}

// UpdateRangePassAI stores the generated comment and its token accounting.
func (d *DB) UpdateRangePassAI(passID int64, comment, modelName string, tokensIn, tokensOut, latencyMs int, errText string) error {
	_, err := d.sql.Exec(
		`UPDATE range_passes SET ai_comment = ?, ai_model = ?, ai_tokens_in = ?,
		   ai_tokens_out = ?, ai_latency_ms = ?, ai_error = ? WHERE id = ?`,
		comment, modelName, tokensIn, tokensOut, latencyMs, errText, passID,
	)
	return err
}

// SaveRangeAICall appends one auditable LLM call.
func (d *DB) SaveRangeAICall(passID int64, modelName string, promptTokens, completionTokens, latencyMs int, ok bool, errText string) error {
	_, err := d.sql.Exec(
		`INSERT INTO range_ai_calls(pass_id, model, prompt_tokens, completion_tokens,
		   total_tokens, latency_ms, ok, error, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		passID, modelName, promptTokens, completionTokens,
		promptTokens+completionTokens, latencyMs, boolInt(ok), errText,
		time.Now().UnixMilli(),
	)
	return err
}

// AIUsage aggregates token consumption and failures.
type AIUsage struct {
	Calls            int64   `json:"calls"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	Failures         int64   `json:"failures"`
	AvgLatencyMs     float64 `json:"avgLatencyMs"`
}

// RangeAIUsage aggregates the AI calls since a Unix-millisecond timestamp.
func (d *DB) RangeAIUsage(since int64) (AIUsage, error) {
	var u AIUsage
	err := d.sql.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(c.prompt_tokens),0), COALESCE(SUM(c.completion_tokens),0),
		        COALESCE(SUM(c.total_tokens),0),
		        COALESCE(SUM(CASE WHEN c.ok = 0 THEN 1 ELSE 0 END),0),
		        COALESCE(AVG(c.latency_ms),0)
		 FROM range_ai_calls c
		 JOIN range_passes p ON p.id = c.pass_id
		 JOIN range_sessions s ON s.id = p.session_id
		 WHERE c.created_at >= ? AND s.uid NOT LIKE 'sim-%'`, since,
	).Scan(&u.Calls, &u.PromptTokens, &u.CompletionTokens, &u.TotalTokens, &u.Failures, &u.AvgLatencyMs)
	return u, err
}

func (d *DB) queryRangePasses(query string, args ...any) ([]model.RangePass, error) {
	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.RangePass
	for rows.Next() {
		p, err := scanRangePass(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanRangeSession(row interface{ Scan(...any) error }) (model.RangeSession, error) {
	var s model.RangeSession
	err := row.Scan(&s.ID, &s.UID, &s.MissionID, &s.Name, &s.Theatre, &s.Aircraft,
		&s.PilotName, &s.Callsign, &s.Training, &s.Source, &s.StartedAt, &s.EndedAt, &s.Notes, &s.OwnerID, &s.ClientID,
		&s.CreatedAt, &s.UpdatedAt)
	return s, err
}

func scanRangePass(row interface{ Scan(...any) error }) (model.RangePass, error) {
	var p model.RangePass
	err := row.Scan(&p.ID, &p.SessionID, &p.Seq, &p.WeaponKind, &p.WeaponName,
		&p.Aircraft, &p.PilotName, &p.Callsign, &p.RangeName, &p.TargetName,
		&p.TargetLat, &p.TargetLng, &p.ImpactLat, &p.ImpactLng,
		&p.DistanceM, &p.BearingDeg, &p.HeadingDeg, &p.DiveAngleDeg,
		&p.AltReleaseM, &p.IASReleaseMs, &p.SlantRangeM, &p.RollDeg, &p.TargetHealthStart, &p.TargetHealthEnd, &p.Quality,
		&p.RoundsFired, &p.RoundsHit, &p.HitPct, &p.Valid,
		&p.AIComment, &p.AIModel, &p.AITokensIn, &p.AITokensOut, &p.AILatencyMs, &p.AIError,
		&p.MissionTimeS, &p.RealTS, &p.CreatedAt)
	if err == nil && p.SlantRangeM > 0 && p.DistanceM > 0 {
		// Angular miss as seen from the release point. One mil is 3.43775 MOA.
		p.Mils = math.Atan2(p.DistanceM, p.SlantRangeM) * 1000
		p.MOA = p.Mils * 3.43775
	}
	return p, err
}

// RangeSessionIDsForMission resolves the range sessions recorded during one
// mission. Sessions written before the mission link existed are matched by their
// start time inside the mission window, with a short slack for clock drift.
func (d *DB) RangeSessionIDsForMission(missionID int64) ([]int64, error) {
	mission, err := d.MissionByID(missionID)
	if err != nil {
		return nil, err
	}
	end := mission.EndedAt
	if end == 0 {
		end = time.Now().UnixMilli()
	}
	start := mission.StartedAt - 120_000 // two minutes of slack
	end += 120_000                       // sessions may start just after the mission row
	rows, err := d.sql.Query(
		`SELECT id FROM range_sessions
		 WHERE deleted_at IS NULL AND uid NOT LIKE 'sim-%'
		   AND (mission_id = ? OR (mission_id IS NULL AND started_at BETWEEN ? AND ?))`,
		missionID, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RangePassesForMission returns every scored pass recorded during one mission,
// whatever its type, so accuracy counters can be shown outside the range page.
func (d *DB) RangePassesForMission(missionID int64, limit int) ([]model.RangePass, error) {
	ids, err := d.RangeSessionIDsForMission(missionID)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return d.RangePasses(RangeFilter{SessionIDs: ids, Limit: limit})
}
