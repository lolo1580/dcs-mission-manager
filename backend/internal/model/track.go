package model

// TrackPoint is one decimated position sample of a unit. Alt is metres above
// sea level and Heading is degrees clockwise from north, matching the live
// telemetry stream.
type TrackPoint struct {
	TS      int64   `json:"ts"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Alt     float64 `json:"alt,omitempty"`
	Heading float64 `json:"heading,omitempty"`
}

// TrackUnit groups the replay samples of one unit. The metadata is taken from
// the unit's own rows, so a track can be drawn even after the unit has left the
// live world.
type TrackUnit struct {
	UnitID    string       `json:"unitId"`
	Name      string       `json:"name,omitempty"`
	Type      string       `json:"type,omitempty"`
	Category  string       `json:"category,omitempty"`
	Coalition string       `json:"coalition,omitempty"`
	Ownship   bool         `json:"ownship,omitempty"`
	Points    []TrackPoint `json:"points"`
}

// TrackLoss is the last known position of a unit that disappeared from the
// world, presumed destroyed or despawned.
type TrackLoss struct {
	UnitID    string  `json:"unitId"`
	Type      string  `json:"type,omitempty"`
	Coalition string  `json:"coalition,omitempty"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	Alt       float64 `json:"alt,omitempty"`
	TS        int64   `json:"ts"`
}

// MissionTrack is the replay payload for one mission: its identity, the
// decimated tracks and the recorded losses.
type MissionTrack struct {
	Mission   Mission     `json:"mission"`
	From      int64       `json:"from,omitempty"`
	To        int64       `json:"to,omitempty"`
	Units     []TrackUnit `json:"units"`
	Losses    []TrackLoss `json:"losses,omitempty"`
	Truncated bool        `json:"truncated,omitempty"`
}
