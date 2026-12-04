package landing

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"dcsmanager/internal/model"
)

// Envelope is the UDP payload emitted on S_EVENT_LAND.
type Envelope struct {
	Type    string         `json:"type"`
	Session SessionPayload `json:"session"`
	Landing LandingPayload `json:"landing"`
}

type SessionPayload struct {
	UID       string `json:"uid"`
	Name      string `json:"name,omitempty"`
	Theatre   string `json:"theatre,omitempty"`
	Aircraft  string `json:"aircraft,omitempty"`
	Pilot     string `json:"pilot,omitempty"`
	Callsign  string `json:"callsign,omitempty"`
	StartedAt int64  `json:"startedAt,omitempty"`
	// Training marks a mission explicitly flagged with DCSM_TRAINING or matched
	// by the DCS-side training mission name list.
	Training bool `json:"training,omitempty"`
}

type LandingPayload struct {
	UID      string  `json:"uid"`
	Aircraft string  `json:"aircraft,omitempty"`
	Pilot    string  `json:"pilot,omitempty"`
	Callsign string  `json:"callsign,omitempty"`
	Airfield string  `json:"airfield,omitempty"`
	Runway   string  `json:"runway,omitempty"`
	SinkMps  float64 `json:"sinkMps"`
	RollDeg  float64 `json:"rollDeg"`
	PitchDeg float64 `json:"pitchDeg"`
	SpeedMps float64 `json:"speedMps"`
	Bounced  bool    `json:"bounced,omitempty"`
	RealTS   int64   `json:"realTs,omitempty"`
}

// Normalize validates a touchdown and computes its score and sink rate in fpm.
func Normalize(e *Envelope, now time.Time) error {
	if e == nil {
		return errors.New("empty payload")
	}
	if !strings.EqualFold(strings.TrimSpace(e.Type), "landing") {
		return fmt.Errorf("unexpected payload type %q", e.Type)
	}
	s := &e.Session
	s.UID = strings.TrimSpace(s.UID)
	s.Name = strings.TrimSpace(s.Name)
	s.Theatre = strings.TrimSpace(s.Theatre)
	s.Aircraft = strings.TrimSpace(s.Aircraft)
	s.Pilot = strings.TrimSpace(s.Pilot)
	s.Callsign = strings.TrimSpace(s.Callsign)
	if s.UID == "" {
		return errors.New("session.uid is required")
	}
	if len(s.UID) > 120 || len(s.Name) > 120 || len(s.Theatre) > 64 ||
		len(s.Aircraft) > 64 || len(s.Pilot) > 80 || len(s.Callsign) > 40 {
		return errors.New("a session field is too long")
	}

	l := &e.Landing
	l.UID = strings.TrimSpace(l.UID)
	l.Aircraft = strings.TrimSpace(l.Aircraft)
	l.Pilot = strings.TrimSpace(l.Pilot)
	l.Callsign = strings.TrimSpace(l.Callsign)
	l.Airfield = strings.TrimSpace(l.Airfield)
	l.Runway = strings.TrimSpace(l.Runway)
	if l.UID == "" {
		return errors.New("landing.uid is required")
	}
	if len(l.UID) > 120 || len(l.Aircraft) > 64 || len(l.Pilot) > 80 ||
		len(l.Callsign) > 40 || len(l.Airfield) > 80 || len(l.Runway) > 32 {
		return errors.New("a landing field is too long")
	}
	if l.Aircraft == "" {
		l.Aircraft = s.Aircraft
	}
	if l.Pilot == "" {
		l.Pilot = s.Pilot
	}
	if l.Callsign == "" {
		l.Callsign = s.Callsign
	}
	if math.IsNaN(l.SinkMps) || math.IsInf(l.SinkMps, 0) || l.SinkMps < 0 || l.SinkMps > 50 {
		return fmt.Errorf("sinkMps out of range: %v", l.SinkMps)
	}
	if math.IsNaN(l.RollDeg) || l.RollDeg < -90 || l.RollDeg > 90 {
		return errors.New("rollDeg out of range")
	}
	if math.IsNaN(l.PitchDeg) || l.PitchDeg < -90 || l.PitchDeg > 90 {
		return errors.New("pitchDeg out of range")
	}
	if math.IsNaN(l.SpeedMps) || l.SpeedMps < 0 || l.SpeedMps > 1000 {
		return errors.New("speedMps out of range")
	}
	if l.RealTS <= 0 {
		l.RealTS = now.UnixMilli()
	}
	return nil
}

// ScoreTurn computes a 0..100 score and its grade. Sink rate dominates; roll
// and pitch are secondary penalties.
func ScoreTurn(sinkMps, rollDeg, pitchDeg float64) (int, string) {
	score := 100.0
	if sinkMps > 1 {
		score -= (sinkMps - 1) * 18
	}
	roll := math.Abs(rollDeg)
	if roll > 3 {
		score -= (roll - 3) * 4
	}
	if pitchDeg < 2 {
		score -= (2 - pitchDeg) * 3
	} else if pitchDeg > 15 {
		score -= (pitchDeg - 15) * 3
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	rounded := int(math.Round(score))
	return rounded, Grade(rounded)
}

func Grade(score int) string {
	switch {
	case score >= 90:
		return "excellent"
	case score >= 75:
		return "good"
	case score >= 55:
		return "fair"
	case score >= 30:
		return "poor"
	default:
		return "hard"
	}
}

func (e Envelope) ToLanding(sessionID int64) model.Landing {
	l := e.Landing
	score, grade := ScoreTurn(l.SinkMps, l.RollDeg, l.PitchDeg)
	return model.Landing{
		UID:        l.UID,
		MissionID:  sessionID,
		SessionUID: e.Session.UID,
		Aircraft:   l.Aircraft,
		PilotName:  l.Pilot,
		Callsign:   l.Callsign,
		Airfield:   l.Airfield,
		Runway:     l.Runway,
		SinkMps:    l.SinkMps,
		SinkFpm:    math.Round(l.SinkMps*196.850394*10) / 10,
		RollDeg:    l.RollDeg,
		PitchDeg:   l.PitchDeg,
		SpeedMps:   l.SpeedMps,
		Score:      score,
		Grade:      grade,
		Bounced:    l.Bounced,
		Training:   e.Session.Training,
		RealTS:     l.RealTS,
	}
}
