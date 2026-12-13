// Package db is the durable store of the manager: mission history, game events,
// chat and per-player statistics. It uses pure-Go SQLite, so the binary stays
// CGO-free and builds without a C toolchain.
package db

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"dcsmanager/internal/idgen"

	_ "modernc.org/sqlite"
)

// DB wraps the SQLite handle.
type DB struct {
	sql *sql.DB
	// openMissionMu serialises the get-or-create of the open mission. Several
	// components (the ingest writer, the tracker, the API) may ask for the open
	// mission at once; without this, they could all see "no open mission" and
	// each insert one, leaving several open missions at a time. It is held only
	// around the short get-or-create, never around I/O of other kinds.
	openMissionMu sync.Mutex
	// syncRevisionMu serialises the server-wide document revision counter.
	syncRevisionMu sync.Mutex
}

// Open opens (and migrates) the database at path. Parent directories are
// created as needed.
func Open(path string) (*DB, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	// WAL improves concurrent read/write behaviour; busy_timeout avoids
	// spurious "database is locked" errors.
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	d := &DB{sql: sqlDB}
	if err := d.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if err := d.BackfillDebriefStats(); err != nil {
		log.Printf("db: debrief statistics backfill: %v", err)
	}
	return d, nil
}

// Close closes the underlying handle.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

func (d *DB) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS missions (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	theatre    TEXT,
	-- source separates real DCS sessions ("live") from simulated ones
	-- ("test"). Test data is kept but excluded from statistics by default, so a
	-- development session can never silently flatter a real career.
	source     TEXT NOT NULL DEFAULT 'live',
	started_at INTEGER NOT NULL,
	ended_at   INTEGER,
	winner     TEXT,
	-- Newest activity recorded for the mission. A stale open mission (DCS
	-- crashed or the manager was stopped) is closed at this time rather than
	-- when the next mission starts, which used to create multi-day durations.
	last_activity_at INTEGER NOT NULL DEFAULT 0,
	abandoned        INTEGER NOT NULL DEFAULT 0,
	-- Outbox flag for the optional desktop-to-server upload. A finished mission
	-- or a new debrief sets it; a successful upload clears it, so the periodic
	-- sync no longer resends every mission.
	sync_dirty INTEGER NOT NULL DEFAULT 1,
	-- Import metadata: a mission uploaded by a desktop is identified by its
	-- owner, the desktop that produced it and the desktop-side mission id.
	owner_id    INTEGER,
	client_id   TEXT,
	external_id INTEGER
);

CREATE TABLE IF NOT EXISTS events (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	mission_id INTEGER REFERENCES missions(id),
	event   TEXT NOT NULL,
	args    TEXT,
	detail  TEXT,
	t       REAL,
	real_ts INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_events_mission ON events(mission_id);
CREATE INDEX IF NOT EXISTS idx_events_event ON events(event);

CREATE TABLE IF NOT EXISTS chat (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	mission_id INTEGER REFERENCES missions(id),
	"from"  TEXT NOT NULL,
	message TEXT NOT NULL,
	real_ts INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_chat_mission ON chat(mission_id);

CREATE TABLE IF NOT EXISTS players (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	ucid      TEXT,
	name      TEXT NOT NULL,
	first_seen INTEGER NOT NULL,
	last_seen  INTEGER NOT NULL,
	UNIQUE(ucid, name)
);
CREATE INDEX IF NOT EXISTS idx_players_ucid ON players(ucid);

CREATE TABLE IF NOT EXISTS player_stats (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	mission_id INTEGER REFERENCES missions(id),
	player_id  INTEGER REFERENCES players(id),
	dcs_player_id INTEGER,
	side       INTEGER,
	slot       TEXT,
	unit_type  TEXT,
	country    TEXT,
	ping       INTEGER,
	crashes    INTEGER,
	kills_car  INTEGER,
	kills_air  INTEGER,
	kills_ship INTEGER,
	score      INTEGER,
	landings   INTEGER,
	ejects     INTEGER,
	real_ts    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_stats_mission ON player_stats(mission_id);
CREATE INDEX IF NOT EXISTS idx_stats_player ON player_stats(player_id);
CREATE INDEX IF NOT EXISTS idx_stats_dcs_player ON player_stats(mission_id, dcs_player_id);

CREATE TABLE IF NOT EXISTS meta (
	key   TEXT PRIMARY KEY,
	value TEXT
);

-- Saved flight plans. The route is a JSON array of waypoints: a plan is edited
-- and saved as one document, so there is no benefit in a separate table.
CREATE TABLE IF NOT EXISTS flight_plans (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	uid            TEXT NOT NULL,
	revision       INTEGER NOT NULL DEFAULT 1,
	owner_id       INTEGER,
	visibility     TEXT NOT NULL DEFAULT 'private',
	deleted_at     INTEGER,
	sync_revision  INTEGER NOT NULL DEFAULT 0,
	dirty          INTEGER NOT NULL DEFAULT 1,
	name           TEXT NOT NULL,
	aircraft       TEXT,
	departure      TEXT,
	arrival        TEXT,
	cruise_alt_ft  INTEGER NOT NULL DEFAULT 0,
	cruise_tas_kt  INTEGER NOT NULL DEFAULT 0,
	fuel_burn_pph  REAL NOT NULL DEFAULT 0,
	reserve_min    INTEGER NOT NULL DEFAULT 0,
	wind_from_deg  INTEGER NOT NULL DEFAULT 0,
	wind_kt        INTEGER NOT NULL DEFAULT 0,
	flight_rules   TEXT NOT NULL DEFAULT 'VFR',
	notes          TEXT,
	route          TEXT NOT NULL DEFAULT '[]',
	created_at     INTEGER NOT NULL,
	updated_at     INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS debriefs (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	mission_id INTEGER REFERENCES missions(id),
	mission    TEXT,
	theatre    TEXT,
	raw        TEXT,
	parsed     TEXT NOT NULL,
	size       INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	external_id INTEGER
);
CREATE INDEX IF NOT EXISTS idx_debriefs_mission ON debriefs(mission_id);

-- Checklists are edited as one document, like flight plans. Progress is kept by
-- each device, so it is deliberately not stored here.
CREATE TABLE IF NOT EXISTS checklists (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	uid         TEXT NOT NULL UNIQUE,
	name        TEXT NOT NULL,
	aircraft    TEXT,
	phase       TEXT NOT NULL,
	description TEXT,
	source      TEXT NOT NULL DEFAULT 'user',
	visibility  TEXT NOT NULL DEFAULT 'private',
	revision    INTEGER NOT NULL DEFAULT 1,
	owner_id    INTEGER,
	deleted_at  INTEGER,
	sync_revision INTEGER NOT NULL DEFAULT 0,
	dirty       INTEGER NOT NULL DEFAULT 1,
	items       TEXT NOT NULL DEFAULT '[]',
	created_at  INTEGER NOT NULL,
	updated_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_checklists_updated ON checklists(updated_at);

-- Per-account library preferences: favourites and an explicit order. Position
-- is -1 until the player reorders the library, so new checklists still appear
-- by recency on a fresh account.
CREATE TABLE IF NOT EXISTS checklist_prefs (
	owner_id   INTEGER NOT NULL,
	uid        TEXT NOT NULL,
	favorite   INTEGER NOT NULL DEFAULT 0,
	position   INTEGER NOT NULL DEFAULT -1,
	updated_at INTEGER NOT NULL,
	dirty      INTEGER NOT NULL DEFAULT 1,
	sync_revision INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(owner_id, uid)
);
CREATE INDEX IF NOT EXISTS idx_checklist_prefs_owner ON checklist_prefs(owner_id);

-- Completed checklist runs. Progress itself stays local to each device; a run
-- is appended when the player finishes or stops an execution, so the squadron
-- can see a shared history without fighting over a live counter.
CREATE TABLE IF NOT EXISTS checklist_runs (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	run_uid        TEXT NOT NULL UNIQUE,
	checklist_uid  TEXT NOT NULL,
	owner_id       INTEGER,
	owner_name     TEXT,
	aircraft       TEXT,
	checked        INTEGER NOT NULL DEFAULT 0,
	total          INTEGER NOT NULL DEFAULT 0,
	completed      INTEGER NOT NULL DEFAULT 0,
	started_at     INTEGER NOT NULL,
	finished_at    INTEGER NOT NULL,
	device         TEXT,
	deleted_at     INTEGER,
	sync_revision  INTEGER NOT NULL DEFAULT 0,
	dirty          INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_checklist_runs_checklist ON checklist_runs(checklist_uid, finished_at DESC);
CREATE INDEX IF NOT EXISTS idx_checklist_runs_owner ON checklist_runs(owner_id, finished_at DESC);
CREATE INDEX IF NOT EXISTS idx_checklist_runs_sync ON checklist_runs(sync_revision);
-- École & Culture G. These tables are created in both profiles for a uniform
-- schema, but only the server profile exposes their API and page.
CREATE TABLE IF NOT EXISTS school_items (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	uid            TEXT NOT NULL UNIQUE,
	kind           TEXT NOT NULL,
	title          TEXT NOT NULL,
	designation    TEXT NOT NULL DEFAULT '',
	summary        TEXT NOT NULL DEFAULT '',
	body_md        TEXT NOT NULL DEFAULT '',
	domain         TEXT NOT NULL DEFAULT '',
	era            TEXT NOT NULL DEFAULT '',
	country        TEXT NOT NULL DEFAULT '',
	manufacturer   TEXT NOT NULL DEFAULT '',
	service_start  INTEGER,
	service_end    INTEGER,
	specs_json     TEXT NOT NULL DEFAULT '[]',
	sources_json   TEXT NOT NULL DEFAULT '[]',
	image_url      TEXT NOT NULL DEFAULT '',
	tags           TEXT NOT NULL DEFAULT '',
	author_id      INTEGER NOT NULL DEFAULT 0,
	status         TEXT NOT NULL DEFAULT 'pending',
	review_note    TEXT NOT NULL DEFAULT '',
	reviewed_by    INTEGER,
	reviewed_at    INTEGER,
	created_at     INTEGER NOT NULL,
	updated_at     INTEGER NOT NULL,
	published_at   INTEGER
);
CREATE INDEX IF NOT EXISTS idx_school_items_kind_status ON school_items(kind, status);
CREATE INDEX IF NOT EXISTS idx_school_items_filters ON school_items(kind, domain, era, status);
CREATE INDEX IF NOT EXISTS idx_school_items_author ON school_items(author_id);

CREATE TABLE IF NOT EXISTS school_questions (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	quiz_uid      TEXT NOT NULL,
	prompt        TEXT NOT NULL,
	choices_json  TEXT NOT NULL DEFAULT '[]',
	correct_index INTEGER NOT NULL DEFAULT 0,
	explanation   TEXT NOT NULL DEFAULT '',
	position      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_school_questions_quiz ON school_questions(quiz_uid, position);

CREATE TABLE IF NOT EXISTS school_progress (
	user_id    INTEGER NOT NULL,
	item_uid   TEXT NOT NULL,
	status     TEXT NOT NULL DEFAULT 'in_progress',
	percent    INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, item_uid)
);
CREATE INDEX IF NOT EXISTS idx_school_progress_user ON school_progress(user_id, updated_at);

CREATE TABLE IF NOT EXISTS school_attempts (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	quiz_uid   TEXT NOT NULL,
	user_id    INTEGER NOT NULL,
	score      INTEGER NOT NULL,
	max_score  INTEGER NOT NULL,
	answers    TEXT NOT NULL DEFAULT '[]',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_school_attempts_user ON school_attempts(user_id, quiz_uid, score);

CREATE TABLE IF NOT EXISTS school_links (
	from_uid TEXT NOT NULL,
	to_uid   TEXT NOT NULL,
	relation TEXT NOT NULL DEFAULT 'see_also',
	PRIMARY KEY (from_uid, to_uid, relation)
);
CREATE INDEX IF NOT EXISTS idx_school_links_to ON school_links(to_uid);

CREATE TABLE IF NOT EXISTS school_taxonomy (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	kind     TEXT NOT NULL,
	slug     TEXT NOT NULL,
	label_fr TEXT NOT NULL,
	label_en TEXT NOT NULL,
	position INTEGER NOT NULL DEFAULT 0,
	UNIQUE (kind, slug)
);

CREATE TABLE IF NOT EXISTS school_revisions (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	item_uid       TEXT NOT NULL,
	title          TEXT NOT NULL,
	designation    TEXT NOT NULL DEFAULT '',
	summary        TEXT NOT NULL DEFAULT '',
	body_md        TEXT NOT NULL DEFAULT '',
	domain         TEXT NOT NULL DEFAULT '',
	era            TEXT NOT NULL DEFAULT '',
	country        TEXT NOT NULL DEFAULT '',
	manufacturer   TEXT NOT NULL DEFAULT '',
	service_start  INTEGER,
	service_end    INTEGER,
	specs_json     TEXT NOT NULL DEFAULT '[]',
	sources_json   TEXT NOT NULL DEFAULT '[]',
	image_url      TEXT NOT NULL DEFAULT '',
	tags           TEXT NOT NULL DEFAULT '',
	links_json     TEXT NOT NULL DEFAULT '[]',
	questions_json TEXT NOT NULL DEFAULT '[]',
	author_id      INTEGER NOT NULL,
	status         TEXT NOT NULL DEFAULT 'pending',
	review_note    TEXT NOT NULL DEFAULT '',
	created_at     INTEGER NOT NULL,
	reviewed_at    INTEGER
);
CREATE INDEX IF NOT EXISTS idx_school_revisions_item ON school_revisions(item_uid, status);

-- Training range: sessions and individual bombing/rocket/gun passes scored by
-- the MOOSE RANGE script. Stored on the desktop; never uploaded in this phase.
CREATE TABLE IF NOT EXISTS range_sessions (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	uid           TEXT NOT NULL UNIQUE,
	mission_id    INTEGER REFERENCES missions(id),
	name          TEXT NOT NULL DEFAULT '',
	theatre       TEXT NOT NULL DEFAULT '',
	aircraft      TEXT NOT NULL DEFAULT '',
	pilot_name    TEXT NOT NULL DEFAULT '',
	callsign      TEXT NOT NULL DEFAULT '',
	training      INTEGER NOT NULL DEFAULT 0,
	source        TEXT NOT NULL DEFAULT 'moose',
	started_at    INTEGER NOT NULL,
	ended_at      INTEGER,
	notes         TEXT NOT NULL DEFAULT '',
	owner_id      INTEGER,
	client_id     TEXT NOT NULL DEFAULT '',
	deleted_at    INTEGER,
	sync_revision INTEGER NOT NULL DEFAULT 0,
	dirty         INTEGER NOT NULL DEFAULT 1,
	created_at    INTEGER NOT NULL,
	updated_at    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_range_sessions_started ON range_sessions(started_at DESC);
CREATE INDEX IF NOT EXISTS idx_range_sessions_owner ON range_sessions(owner_id, started_at DESC);

CREATE TABLE IF NOT EXISTS range_passes (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id      INTEGER NOT NULL REFERENCES range_sessions(id),
	seq             INTEGER NOT NULL DEFAULT 0,
	weapon_kind     TEXT NOT NULL,
	weapon_name     TEXT NOT NULL DEFAULT '',
	aircraft        TEXT NOT NULL DEFAULT '',
	pilot_name      TEXT NOT NULL DEFAULT '',
	callsign        TEXT NOT NULL DEFAULT '',
	range_name      TEXT NOT NULL DEFAULT '',
	target_name     TEXT NOT NULL DEFAULT '',
	target_lat      REAL,
	target_lng      REAL,
	impact_lat      REAL,
	impact_lng      REAL,
	distance_m      REAL NOT NULL DEFAULT 0,
	bearing_deg     REAL NOT NULL DEFAULT 0,
	heading_deg     REAL NOT NULL DEFAULT 0,
	dive_angle_deg  REAL NOT NULL DEFAULT 0,
	roll_deg        REAL NOT NULL DEFAULT 0,
	alt_release_m   REAL NOT NULL DEFAULT 0,
	ias_release_ms  REAL NOT NULL DEFAULT 0,
	slant_range_m   REAL NOT NULL DEFAULT 0,
	quality         TEXT NOT NULL DEFAULT '',
	rounds_fired    INTEGER NOT NULL DEFAULT 0,
	rounds_hit      INTEGER NOT NULL DEFAULT 0,
	hit_pct         REAL NOT NULL DEFAULT 0,
	valid           INTEGER NOT NULL DEFAULT 1,
	target_health_start REAL NOT NULL DEFAULT 0,
	target_health_end   REAL NOT NULL DEFAULT 0,
	ai_comment      TEXT NOT NULL DEFAULT '',
	ai_model        TEXT NOT NULL DEFAULT '',
	ai_tokens_in    INTEGER NOT NULL DEFAULT 0,
	ai_tokens_out   INTEGER NOT NULL DEFAULT 0,
	ai_latency_ms   INTEGER NOT NULL DEFAULT 0,
	ai_error        TEXT NOT NULL DEFAULT '',
	mission_time_s  REAL NOT NULL DEFAULT 0,
	real_ts         INTEGER NOT NULL,
	created_at      INTEGER NOT NULL,
	UNIQUE(session_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_range_passes_session ON range_passes(session_id, seq);
CREATE INDEX IF NOT EXISTS idx_range_passes_filters ON range_passes(aircraft, weapon_kind, pilot_name, real_ts);
CREATE INDEX IF NOT EXISTS idx_range_passes_ts ON range_passes(real_ts DESC);

-- One row per LLM call, so token usage and latency can be audited without
-- widening the pass table further.
CREATE TABLE IF NOT EXISTS range_ai_calls (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	pass_id           INTEGER NOT NULL REFERENCES range_passes(id),
	model             TEXT NOT NULL DEFAULT '',
	prompt_tokens     INTEGER NOT NULL DEFAULT 0,
	completion_tokens INTEGER NOT NULL DEFAULT 0,
	total_tokens      INTEGER NOT NULL DEFAULT 0,
	latency_ms        INTEGER NOT NULL DEFAULT 0,
	ok                INTEGER NOT NULL DEFAULT 1,
	error             TEXT NOT NULL DEFAULT '',
	created_at        INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_range_ai_calls_pass ON range_ai_calls(pass_id);
CREATE INDEX IF NOT EXISTS idx_range_ai_calls_created ON range_ai_calls(created_at DESC);

-- Touchdown scores captured by the landing hook (S_EVENT_LAND).
CREATE TABLE IF NOT EXISTS landing_scores (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	uid         TEXT NOT NULL UNIQUE,
	mission_id  INTEGER REFERENCES missions(id),
	session_uid TEXT NOT NULL DEFAULT '',
	aircraft    TEXT NOT NULL DEFAULT '',
	pilot_name  TEXT NOT NULL DEFAULT '',
	callsign    TEXT NOT NULL DEFAULT '',
	airfield    TEXT NOT NULL DEFAULT '',
	runway      TEXT NOT NULL DEFAULT '',
	sink_mps    REAL NOT NULL DEFAULT 0,
	sink_fpm    REAL NOT NULL DEFAULT 0,
	roll_deg    REAL NOT NULL DEFAULT 0,
	pitch_deg   REAL NOT NULL DEFAULT 0,
	speed_mps   REAL NOT NULL DEFAULT 0,
	score       INTEGER NOT NULL DEFAULT 0,
	grade       TEXT NOT NULL DEFAULT '',
	bounced     INTEGER NOT NULL DEFAULT 0,
	training    INTEGER NOT NULL DEFAULT 0,
	real_ts     INTEGER NOT NULL,
	created_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_landing_scores_ts ON landing_scores(real_ts DESC);
CREATE INDEX IF NOT EXISTS idx_landing_scores_filters ON landing_scores(aircraft, pilot_name, airfield, real_ts);

-- Server-wide revision counter for document synchronisation.
CREATE TABLE IF NOT EXISTS server_meta (
	key   TEXT PRIMARY KEY,
	value INTEGER NOT NULL DEFAULT 0
);

-- Versions rejected by last-write-wins, kept for inspection.
CREATE TABLE IF NOT EXISTS conflict_copies (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	kind       TEXT NOT NULL,
	uid        TEXT NOT NULL,
	owner_id   INTEGER,
	revision   INTEGER,
	updated_at INTEGER,
	payload    TEXT NOT NULL,
	reason     TEXT,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_conflict_owner ON conflict_copies(owner_id);

-- Accounts, sessions and personal tokens. They are unused by the desktop
-- binary, but keeping one schema means a desktop database can become a server
-- database without a conversion step.
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
	display_name  TEXT,
	email         TEXT,
	password_hash TEXT NOT NULL,
	role          TEXT NOT NULL DEFAULT 'member',
	active        INTEGER NOT NULL DEFAULT 1,
	dcs_names     TEXT NOT NULL DEFAULT '[]',
	created_at    INTEGER NOT NULL,
	last_login_at INTEGER
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	user_agent TEXT
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expiry ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS password_resets (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	used_at    INTEGER
);
CREATE INDEX IF NOT EXISTS idx_password_resets_user ON password_resets(user_id);
CREATE INDEX IF NOT EXISTS idx_password_resets_expiry ON password_resets(expires_at);

CREATE TABLE IF NOT EXISTS api_tokens (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name         TEXT NOT NULL,
	token_hash   TEXT NOT NULL UNIQUE,
	kind         TEXT NOT NULL DEFAULT 'desktop',
	scopes       TEXT NOT NULL DEFAULT 'sync',
	expires_at   INTEGER,
	created_at   INTEGER NOT NULL,
	last_used_at INTEGER
);
CREATE INDEX IF NOT EXISTS idx_api_tokens_user ON api_tokens(user_id);

CREATE TABLE IF NOT EXISTS audit_log (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
	action  TEXT NOT NULL,
	detail  TEXT,
	real_ts INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_log(real_ts);

-- Position and telemetry samples over time.
CREATE TABLE IF NOT EXISTS track_positions (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	mission_id INTEGER REFERENCES missions(id),
	unit_id    TEXT NOT NULL,
	name       TEXT,
	type       TEXT,
	category   TEXT,
	coalition  TEXT,
	lat        REAL NOT NULL,
	lng        REAL NOT NULL,
	alt        REAL,
	heading    REAL,
	speed      REAL,
	g          REAL,
	ownship    INTEGER NOT NULL DEFAULT 0,
	real_ts    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_track_mission ON track_positions(mission_id);
CREATE INDEX IF NOT EXISTS idx_track_unit ON track_positions(mission_id, unit_id);
CREATE INDEX IF NOT EXISTS idx_track_ts ON track_positions(real_ts);

-- Units that vanished from the world (presumed destroyed/despawned).
CREATE TABLE IF NOT EXISTS losses (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	mission_id INTEGER REFERENCES missions(id),
	unit_id    TEXT NOT NULL,
	type       TEXT,
	category   TEXT,
	coalition  TEXT,
	lat        REAL NOT NULL,
	lng        REAL NOT NULL,
	alt        REAL,
	ownship    INTEGER NOT NULL DEFAULT 0,
	real_ts    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_losses_mission ON losses(mission_id);
CREATE INDEX IF NOT EXISTS idx_losses_ts ON losses(real_ts);
`

	// Indexes are created after the additive migrations, because an index may
	// reference a column that only exists once a migration has added it (which
	// is the case for idx_missions_source on databases predating the column).
	const indexes = `
CREATE INDEX IF NOT EXISTS idx_missions_source ON missions(source);
CREATE INDEX IF NOT EXISTS idx_stats_player_ts ON player_stats(player_id, real_ts);
CREATE UNIQUE INDEX IF NOT EXISTS idx_flight_plans_uid ON flight_plans(uid);
CREATE UNIQUE INDEX IF NOT EXISTS idx_missions_import
	ON missions(owner_id, client_id, external_id) WHERE external_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_debriefs_import
	ON debriefs(mission_id, external_id) WHERE external_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_flight_plans_sync ON flight_plans(sync_revision);
CREATE INDEX IF NOT EXISTS idx_checklists_sync ON checklists(sync_revision);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email ON users(email)
	WHERE email IS NOT NULL AND email <> '';
`

	if _, err := d.sql.Exec(schema); err != nil {
		return err
	}
	if err := d.seedSchoolTaxonomy(); err != nil {
		return err
	}
	if err := d.migrations(); err != nil {
		return err
	}
	if _, err := d.sql.Exec(indexes); err != nil {
		return err
	}
	return d.ensureSingleOpenMissionIndex()
}

// ensureSingleOpenMissionIndex enforces "at most one open mission" at the database
// level, so a race between components cannot leave several missions open. A
// previously written database may already violate it, so older duplicates are
// reconciled (all but the newest are closed) before the index is created.
func (d *DB) ensureSingleOpenMissionIndex() error {
	const create = `CREATE UNIQUE INDEX IF NOT EXISTS idx_missions_one_open
		ON missions((1)) WHERE ended_at IS NULL`
	if _, err := d.sql.Exec(create); err == nil {
		return nil
	}

	// Reconcile a database that predates the constraint: close every open mission
	// but the most recent one, and mark the duplicates as abandoned.
	if _, err := d.sql.Exec(`
		UPDATE missions SET ended_at = started_at, abandoned = 1
		WHERE ended_at IS NULL
		  AND id <> (SELECT id FROM missions WHERE ended_at IS NULL ORDER BY id DESC LIMIT 1)`,
	); err != nil {
		return err
	}
	_, err := d.sql.Exec(create)
	return err
}

// migrations applies additive schema changes to databases created by an older
// version. `CREATE TABLE IF NOT EXISTS` never alters an existing table, so a
// database written before a column existed must be upgraded here.
func (d *DB) migrations() error {
	if err := d.ensureColumn("missions", "source", "TEXT NOT NULL DEFAULT 'live'"); err != nil {
		return err
	}
	if err := d.ensureColumn("missions", "sync_dirty", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	if err := d.ensureColumn("player_stats", "country", "TEXT"); err != nil {
		return err
	}
	// Flight plans gained a stable identifier and a revision counter for future
	// synchronisation. Existing plans get an identifier before the unique index
	// is created.
	if err := d.ensureColumn("flight_plans", "uid", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := d.ensureColumn("flight_plans", "revision", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	// Server imports: a mission uploaded by a desktop is identified by its
	// owner, client and desktop-side id. The columns are empty on the desktop.
	if err := d.ensureColumn("missions", "owner_id", "INTEGER"); err != nil {
		return err
	}
	if err := d.ensureColumn("missions", "client_id", "TEXT"); err != nil {
		return err
	}
	if err := d.ensureColumn("missions", "external_id", "INTEGER"); err != nil {
		return err
	}
	if err := d.ensureColumn("debriefs", "external_id", "INTEGER"); err != nil {
		return err
	}
	// Document ownership and synchronisation.
	if err := d.ensureColumn("users", "email", "TEXT"); err != nil {
		return err
	}
	// Scoped personal tokens: existing rows become desktop/sync so the desktop
	// synchronisation keeps working without a migration step for the user.
	if err := d.ensureColumn("api_tokens", "kind", "TEXT NOT NULL DEFAULT 'desktop'"); err != nil {
		return err
	}
	if err := d.ensureColumn("api_tokens", "scopes", "TEXT NOT NULL DEFAULT 'sync'"); err != nil {
		return err
	}
	if err := d.ensureColumn("api_tokens", "expires_at", "INTEGER"); err != nil {
		return err
	}
	if err := d.ensureColumn("flight_plans", "owner_id", "INTEGER"); err != nil {
		return err
	}
	if err := d.ensureColumn("flight_plans", "visibility", "TEXT NOT NULL DEFAULT 'private'"); err != nil {
		return err
	}
	if err := d.ensureColumn("flight_plans", "deleted_at", "INTEGER"); err != nil {
		return err
	}
	if err := d.ensureColumn("flight_plans", "sync_revision", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := d.ensureColumn("flight_plans", "dirty", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	if err := d.ensureColumn("checklists", "owner_id", "INTEGER"); err != nil {
		return err
	}
	if err := d.ensureColumn("checklists", "deleted_at", "INTEGER"); err != nil {
		return err
	}
	if err := d.ensureColumn("checklists", "sync_revision", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := d.ensureColumn("checklists", "dirty", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	if err := d.ensureColumn("checklist_prefs", "dirty", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	if err := d.ensureColumn("checklist_prefs", "sync_revision", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	// The index depends on sync_revision, which is added above for databases
	// created by an intermediate 2.2 build. Creating it in the schema block
	// would fail before this migration had a chance to add the column.
	if _, err := d.sql.Exec(
		`CREATE INDEX IF NOT EXISTS idx_checklist_prefs_sync ON checklist_prefs(owner_id, sync_revision)`,
	); err != nil {
		return err
	}
	// Mission duration repair: the columns then the one-off backfill that fixes
	// databases written before stale sessions were closed at their last activity.
	if err := d.ensureColumn("missions", "last_activity_at", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := d.ensureColumn("missions", "abandoned", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := d.repairMissionDurations(); err != nil {
		return err
	}
	// Training-range AI columns were added after the first 2.3 development
	// build. The table may not exist at all on an older database; ensureColumn
	// simply reports the missing table, so guard on existence first.
	if d.tableExists("range_sessions") {
		if err := d.ensureColumn("range_sessions", "callsign", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
		if err := d.ensureColumn("range_sessions", "training", "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
		if err := d.ensureColumn("range_sessions", "source", "TEXT NOT NULL DEFAULT 'moose'"); err != nil {
			return err
		}
	}
	if d.tableExists("landing_scores") {
		if err := d.ensureColumn("landing_scores", "training", "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if d.tableExists("range_passes") {
		for _, column := range []struct{ name, def string }{
			{"valid", "INTEGER NOT NULL DEFAULT 1"},
			{"slant_range_m", "REAL NOT NULL DEFAULT 0"},
			{"roll_deg", "REAL NOT NULL DEFAULT 0"},
			{"target_health_start", "REAL NOT NULL DEFAULT 0"},
			{"target_health_end", "REAL NOT NULL DEFAULT 0"},
			{"ai_comment", "TEXT NOT NULL DEFAULT ''"},
			{"ai_model", "TEXT NOT NULL DEFAULT ''"},
			{"ai_tokens_in", "INTEGER NOT NULL DEFAULT 0"},
			{"ai_tokens_out", "INTEGER NOT NULL DEFAULT 0"},
			{"ai_latency_ms", "INTEGER NOT NULL DEFAULT 0"},
			{"ai_error", "TEXT NOT NULL DEFAULT ''"},
		} {
			if err := d.ensureColumn("range_passes", column.name, column.def); err != nil {
				return err
			}
		}
	}
	return d.backfillFlightPlanUIDs()
}

// staleMissionAfter is the longest silence accepted inside a running mission.
// DCS sends player snapshots periodically, so a mission with no activity for
// longer than this was interrupted (crash, manager stopped) rather than flown.
const staleMissionAfter = 6 * time.Hour

// repairMissionDurations backfills the last activity of existing missions and
// clamps durations that were inflated by a late close. It is idempotent: after
// the first run there is nothing left to repair, and a mission with continuous
// activity is never shortened.
func (d *DB) repairMissionDurations() error {
	// Backfill from every child table. Missions that were only imported may
	// still have their activity in events, chat, snapshots or tracks.
	if _, err := d.sql.Exec(`
		UPDATE missions SET last_activity_at = COALESCE((
			SELECT MAX(ts) FROM (
				SELECT MAX(real_ts) AS ts FROM events WHERE mission_id = missions.id
				UNION ALL SELECT MAX(real_ts) FROM chat WHERE mission_id = missions.id
				UNION ALL SELECT MAX(real_ts) FROM player_stats WHERE mission_id = missions.id
				UNION ALL SELECT MAX(real_ts) FROM track_positions WHERE mission_id = missions.id
				UNION ALL SELECT MAX(real_ts) FROM losses WHERE mission_id = missions.id
			)
		), 0)
		WHERE last_activity_at = 0`); err != nil {
		return err
	}

	now := time.Now().UnixMilli()
	stale := staleMissionAfter.Milliseconds()

	// Close an open mission left behind by a previous run once it has been
	// silent for longer than the stale threshold.
	if _, err := d.sql.Exec(`
		UPDATE missions SET
			ended_at = CASE WHEN COALESCE(last_activity_at,0) = 0 THEN started_at ELSE last_activity_at END,
			abandoned = 1
		WHERE ended_at IS NULL
		  AND ((COALESCE(last_activity_at,0) = 0 AND ? - started_at > ?)
		    OR (COALESCE(last_activity_at,0) > 0 AND ? - last_activity_at > ?))`,
		now, stale, now, stale); err != nil {
		return err
	}

	// Repair sessions that were closed days after their last activity.
	if _, err := d.sql.Exec(`
		UPDATE missions SET
			ended_at = CASE WHEN COALESCE(last_activity_at,0) = 0 THEN started_at ELSE last_activity_at END,
			abandoned = 1
		WHERE ended_at IS NOT NULL
		  AND ended_at - started_at > ?
		  AND (COALESCE(last_activity_at,0) = 0 OR ended_at - last_activity_at > ?)`,
		stale, stale); err != nil {
		return err
	}
	return nil
}

// backfillFlightPlanUIDs gives an identifier to plans written by a version that
// predates the uid column.
func (d *DB) backfillFlightPlanUIDs() error {
	rows, err := d.sql.Query(`SELECT id FROM flight_plans WHERE uid IS NULL OR uid = ''`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, id := range ids {
		if _, err := d.sql.Exec(`UPDATE flight_plans SET uid = ? WHERE id = ?`, idgen.New("fp_"), id); err != nil {
			return err
		}
	}
	return nil
}

// tableExists reports whether a table is present. It keeps additive migrations
// from touching a table that a very old database never created.
func (d *DB) tableExists(name string) bool {
	var n int
	if err := d.sql.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name,
	).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// ensureColumn adds a column to a table when it is missing. It is a no-op on
// databases that already have it, which makes it safe to run on every start.
func (d *DB) ensureColumn(table, column, definition string) error {
	rows, err := d.sql.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var (
			cid       int
			name      string
			ctype     string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if found {
		return nil
	}
	_, err = d.sql.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	return err
}

// SQL exposes the raw handle for packages that need it (stats queries).
func (d *DB) SQL() *sql.DB {
	return d.sql
}
