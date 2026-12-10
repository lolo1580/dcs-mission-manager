package db

import (
	"database/sql"
	"time"

	"dcsmanager/internal/checklist"
	"dcsmanager/internal/flightplan"
	"dcsmanager/internal/model"
)

// Store is the persistence contract the rest of the manager depends on, so
// consumers talk to this interface rather than to *DB. It is implemented by the
// pure-Go SQLite store.
//
// The interface is deliberately the union of what the consumers need, not every
// method *DB has: SQL() stays off it on purpose (it is an escape hatch for tests
// and maintenance), and the statistics queries go through Query/QueryRow instead.
type Store interface {
	// Lifecycle.
	Close() error

	// Missions.
	EnsureMission(name, theatre string) (int64, error)
	EnsureMissionTagged(name, theatre, source string) (int64, error)
	StartMission(name, theatre, source string) (int64, error)
	OpenMissionID() int64
	EndOpenMission(winner string) error
	UpgradeMissionSource(id int64, source string) error
	CountMissions(source string) (int, error)
	Missions(limit int) ([]model.Mission, error)
	MissionsWithSource(source string, limit int) ([]model.Mission, error)
	MissionsWithData(source string, limit int) ([]model.Mission, error)
	MissionsForPilot(pilot string, limit int) ([]model.Mission, error)
	MissionsSince(sinceID int64, limit int) ([]model.Mission, error)
	MissionByID(id int64) (model.Mission, error)

	// Events, chat and statistics snapshots.
	SaveEvent(missionID int64, e model.Event) error
	SaveChat(missionID int64, c model.Chat) error
	SaveStats(missionID, playerID int64, p model.Player) error
	RecentEvents(limit int) ([]model.Event, error)
	RecentChat(limit int) ([]model.Chat, error)
	EventsSince(sinceID int64, limit int) ([]model.Event, error)
	ChatSince(sinceID int64, limit int) ([]model.Chat, error)

	// Player identities.
	UpsertPlayer(ucid, name string) (int64, error)

	// Position tracking.
	SaveSamples(missionID int64, samples []model.Sample) error
	SaveLoss(missionID int64, s model.Sample) error
	MissionTrack(missionID int64, limit int, units []string) (model.MissionTrack, error)
	PruneTracking(olderThan time.Duration) (int64, error)

	// Debriefs.
	SaveDebrief(rec model.Debrief) (model.Debrief, error)
	Debriefs(limit int) ([]model.Debrief, error)
	Debrief(id int64) (model.Debrief, error)

	// Maintenance.
	PurgeMission(id int64) (PurgeResult, error)
	PurgeSource(source string) (PurgeResult, error)
	PurgeAll() (PurgeResult, error)

	// Flight plans.
	SaveFlightPlan(plan flightplan.Plan) (flightplan.Plan, error)
	SaveFlightPlanFor(ownerID int64, plan flightplan.Plan) (flightplan.Plan, error)
	FlightPlans(limit int) ([]flightplan.Plan, error)
	FlightPlansFor(ownerID int64, admin bool, limit int) ([]flightplan.Plan, error)
	FlightPlan(id int64) (flightplan.Plan, error)
	FlightPlanFor(id, ownerID int64, admin bool) (flightplan.Plan, error)
	DeleteFlightPlan(id int64) error
	DeleteFlightPlanFor(id, ownerID int64, admin bool) error

	// Checklists.
	SaveChecklist(c checklist.Checklist) (checklist.Checklist, error)
	SaveChecklistFor(ownerID int64, c checklist.Checklist) (checklist.Checklist, error)
	Checklists(limit int) ([]checklist.Checklist, error)
	ChecklistsFor(ownerID int64, admin bool, limit int) ([]checklist.Checklist, error)
	Checklist(uid string) (checklist.Checklist, error)
	ChecklistOwner(uid string) (int64, bool, error)
	ChecklistFor(uid string, ownerID int64, admin bool) (checklist.Checklist, error)
	DeleteChecklist(uid string) error
	DeleteChecklistFor(uid string, ownerID int64, admin bool) error

	// Checklist preferences and execution history.
	ChecklistPrefs(ownerID int64) ([]checklist.Pref, error)
	SaveChecklistPrefs(ownerID int64, prefs []checklist.Pref) ([]checklist.Pref, error)
	ExportChecklistPrefsForSync(limit int) ([]checklist.Pref, error)
	MarkChecklistPrefsSynced(prefs []checklist.Pref) error
	ApplySyncedChecklistPref(p checklist.Pref) (bool, error)
	UpsertChecklistPrefFromSync(ownerID int64, p checklist.Pref) (checklist.Pref, bool, error)
	SyncChecklistPrefs(since int64, ownerID int64, limit int) ([]checklist.Pref, error)
	SaveChecklistRunFor(ownerID int64, admin bool, ownerName string, r checklist.Run) (checklist.Run, error)
	ChecklistRunsFor(checklistUID string, limit int) ([]checklist.Run, error)
	LatestChecklistRuns(ownerID int64, admin bool, limit int) ([]checklist.Run, error)
	ExportChecklistRunsForSync(limit int) ([]checklist.Run, error)
	MarkChecklistRunsSynced(runs []checklist.Run) error
	ApplySyncedChecklistRun(r checklist.Run) (bool, error)
	UpsertChecklistRunFromSync(ownerID int64, admin bool, ownerName string, r checklist.Run) (checklist.Run, bool, error)
	SyncChecklistRuns(since int64, ownerID int64, admin bool, limit int) ([]checklist.Run, error)

	// Training range.
	SaveRangeSession(s model.RangeSession) (model.RangeSession, error)
	RangeSessionByUID(uid string) (model.RangeSession, error)
	RangeSessions(limit, offset int) ([]model.RangeSession, error)
	SaveRangePass(sessionID int64, pass model.RangePass) (model.RangePass, error)
	RangePasses(filter RangeFilter) ([]model.RangePass, error)
	RangePassesForSession(sessionID int64, limit int) ([]model.RangePass, error)
	LatestRangeSession() (model.RangeSession, error)
	PurgeSimulatedRangeSessions() (PurgeRangeResult, error)
	UpdateRangePassAI(passID int64, comment, modelName string, tokensIn, tokensOut, latencyMs int, errText string) error

	// Landing scores.
	SaveLanding(l model.Landing) (model.Landing, bool, error)
	LandingByUID(uid string) (model.Landing, error)
	Landings(filter LandingFilter) ([]model.Landing, error)
	LatestLanding() (model.Landing, error)
	PurgeSimulatedLandings() (int64, error)
	SaveRangeAICall(passID int64, modelName string, promptTokens, completionTokens, latencyMs int, ok bool, errText string) error
	RangeAIUsage(since int64) (AIUsage, error)

	// Querier lets the statistics package run its own read queries. It is on the
	// interface (rather than exposing the raw *sql.DB) so a non-SQLite
	// implementation can rebind placeholders to its own dialect.
	Querier
}

// Querier is the read-only SQL surface the statistics package needs. It is put
// on the interface (rather than exposing the raw *sql.DB) so the statistics code
// depends only on what it actually uses.
type Querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Compile-time proof that the SQLite store satisfies the contract.
var _ Store = (*DB)(nil)

// Query runs a read query through the underlying handle. It exists so that
// consumers never reach for SQL() directly.
func (d *DB) Query(query string, args ...any) (*sql.Rows, error) {
	return d.sql.Query(query, args...)
}

// QueryRow runs a single-row read query through the underlying handle.
func (d *DB) QueryRow(query string, args ...any) *sql.Row {
	return d.sql.QueryRow(query, args...)
}
