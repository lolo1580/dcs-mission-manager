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
	AltReleaseM  float64 `json:"altReleaseM"`
	IASReleaseMs float64 `json:"iasReleaseMs"`

	Quality string `json:"quality,omitempty"`

	RoundsFired int     `json:"roundsFired,omitempty"`
	RoundsHit   int     `json:"roundsHit,omitempty"`
	HitPct      float64 `json:"hitPct,omitempty"`

	MissionTimeS float64 `json:"missionTimeS,omitempty"`
	RealTS       int64   `json:"realTs"`
	CreatedAt    int64   `json:"createdAt,omitempty"`
}
