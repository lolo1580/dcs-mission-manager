package model

// Landing is one scored touchdown. SinkMps is the vertical speed at touchdown
// (positive downwards), roll and pitch are degrees, speed is ground speed.
type Landing struct {
	ID         int64  `json:"id,omitempty"`
	UID        string `json:"uid"`
	MissionID  int64  `json:"missionId,omitempty"`
	SessionUID string `json:"sessionUid,omitempty"`
	Aircraft   string `json:"aircraft,omitempty"`
	PilotName  string `json:"pilot,omitempty"`
	Callsign   string `json:"callsign,omitempty"`
	Airfield   string `json:"airfield,omitempty"`
	Runway     string `json:"runway,omitempty"`

	SinkMps  float64 `json:"sinkMps"`
	SinkFpm  float64 `json:"sinkFpm"`
	RollDeg  float64 `json:"rollDeg"`
	PitchDeg float64 `json:"pitchDeg"`
	SpeedMps float64 `json:"speedMps"`

	Score   int    `json:"score"`
	Grade   string `json:"grade"`
	Bounced bool   `json:"bounced,omitempty"`
	// Training is true when the DCS mission was flagged as training.
	Training bool `json:"training,omitempty"`

	RealTS    int64 `json:"realTs"`
	CreatedAt int64 `json:"createdAt,omitempty"`
}
