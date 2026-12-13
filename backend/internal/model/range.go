package model

// RangeSession is one training-range session: a pilot flying one aircraft on a
// range during one DCS mission.
type RangeSession struct {
	ID        int64  `json:"id,omitempty"`
	UID       string `json:"uid"`
	MissionID int64  `json:"missionId,omitempty"`
	Name      string `json:"name,omitempty"`
	Theatre   string `json:"theatre,omitempty"`
	Aircraft  string `json:"aircraft,omitempty"`
	PilotName string `json:"pilot,omitempty"`
	Callsign  string `json:"callsign,omitempty"`
	// Source is the scoring source: "moose" (RANGE hook) or "dcs-exporter".
	Source string `json:"source,omitempty"`
	// Training is true when the DCS mission was flagged as training (explicit
	// DCSM_TRAINING flag or a name in the training mission list).
	Training  bool   `json:"training,omitempty"`
	StartedAt int64  `json:"startedAt"`
	EndedAt   int64  `json:"endedAt,omitempty"`
	Notes     string `json:"notes,omitempty"`
	OwnerID   int64  `json:"ownerId,omitempty"`
	ClientID  string `json:"clientId,omitempty"`
	CreatedAt int64  `json:"createdAt,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`

	// PassCount is filled by listing queries, not stored.
	PassCount int `json:"passCount,omitempty"`
}

// RangePass is one bombing, rocket or gun pass. Distances are metres, angles
// degrees, speeds m/s and timestamps Unix milliseconds.
type RangePass struct {
	ID         int64  `json:"id,omitempty"`
	SessionID  int64  `json:"sessionId"`
	Seq        int    `json:"seq"`
	WeaponKind string `json:"weaponKind"` // bomb, rocket, gun
	WeaponName string `json:"weaponName,omitempty"`
	Aircraft   string `json:"aircraft,omitempty"`
	PilotName  string `json:"pilot,omitempty"`
	Callsign   string `json:"callsign,omitempty"`
	RangeName  string `json:"rangeName,omitempty"`
	TargetName string `json:"targetName,omitempty"`

	TargetLat *float64 `json:"targetLat,omitempty"`
	TargetLng *float64 `json:"targetLng,omitempty"`
	ImpactLat *float64 `json:"impactLat,omitempty"`
	ImpactLng *float64 `json:"impactLng,omitempty"`

	DistanceM    float64 `json:"distanceM"`
	BearingDeg   float64 `json:"bearingDeg"`
	HeadingDeg   float64 `json:"headingDeg"`
	DiveAngleDeg float64 `json:"diveAngleDeg,omitempty"`
	RollDeg      float64 `json:"rollDeg,omitempty"`
	AltReleaseM  float64 `json:"altReleaseM"`
	IASReleaseMs float64 `json:"iasReleaseMs"`
	// Target health before and after the pass, when the source reports it
	// (BDA). Zero means unknown.
	TargetHealthStart float64 `json:"targetHealthStart,omitempty"`
	TargetHealthEnd   float64 `json:"targetHealthEnd,omitempty"`
	// SlantRangeM is the release-to-target distance when the scoring source
	// provides it. MOOSE RANGE does not, so it stays 0 and Mils/MOA stay 0.
	SlantRangeM float64 `json:"slantRangeM,omitempty"`
	// Mils and MOA are derived at read time from DistanceM and SlantRangeM.
	Mils float64 `json:"mils,omitempty"`
	MOA  float64 `json:"moa,omitempty"`

	Quality string `json:"quality,omitempty"`

	RoundsFired int     `json:"roundsFired,omitempty"`
	RoundsHit   int     `json:"roundsHit,omitempty"`
	HitPct      float64 `json:"hitPct,omitempty"`
	// Valid is false for a strafing pass that crossed the foul line. Bomb and
	// rocket passes are always valid once scored.
	Valid bool `json:"valid"`

	// AI comment generated for this pass, with its token accounting.
	AIComment   string `json:"aiComment,omitempty"`
	AIModel     string `json:"aiModel,omitempty"`
	AITokensIn  int    `json:"aiTokensIn,omitempty"`
	AITokensOut int    `json:"aiTokensOut,omitempty"`
	AILatencyMs int    `json:"aiLatencyMs,omitempty"`
	AIError     string `json:"aiError,omitempty"`

	MissionTimeS float64 `json:"missionTimeS,omitempty"`
	RealTS       int64   `json:"realTs"`
	CreatedAt    int64   `json:"createdAt,omitempty"`
}
