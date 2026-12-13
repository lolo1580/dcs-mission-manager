package training

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"dcsmanager/internal/model"
)

// Envelope is the UDP/HTTP payload emitted by the DCS RANGE hook.
type Envelope struct {
	Type    string         `json:"type"`
	Session SessionPayload `json:"session"`
	Pass    PassPayload    `json:"pass"`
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

type PassPayload struct {
	Seq        int    `json:"seq"`
	WeaponKind string `json:"weaponKind"`
	WeaponName string `json:"weaponName,omitempty"`
	Aircraft   string `json:"aircraft,omitempty"`
	Pilot      string `json:"pilot,omitempty"`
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
	AltReleaseM  float64 `json:"altReleaseM,omitempty"`
	IASReleaseMs float64 `json:"iasReleaseMs,omitempty"`
	SlantRangeM  float64 `json:"slantRangeM,omitempty"`

	Quality string `json:"quality,omitempty"`

	RoundsFired int     `json:"roundsFired,omitempty"`
	RoundsHit   int     `json:"roundsHit,omitempty"`
	HitPct      float64 `json:"hitPct,omitempty"`
	// Valid is a pointer so an omitted field is derived (gun: quality != miss)
	// instead of silently defaulting to false.
	Valid *bool `json:"valid,omitempty"`

	MissionTimeS float64 `json:"missionTimeS,omitempty"`
	RealTS       int64   `json:"realTs,omitempty"`
}

var weaponKinds = map[string]string{
	"bomb":    "bomb",
	"bombs":   "bomb",
	"rocket":  "rocket",
	"rockets": "rocket",
	"gun":     "gun",
	"cannon":  "gun",
	"strafe":  "gun",
}

// NormalizeEnvelope trims, defaults and validates one pass. It is the single
// gate shared by the UDP listener and the HTTP test endpoint.
func NormalizeEnvelope(e *Envelope, now time.Time) error {
	if e == nil {
		return errors.New("empty payload")
	}
	if !strings.EqualFold(strings.TrimSpace(e.Type), "range_pass") {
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
	if len(s.UID) > 120 {
		return errors.New("session.uid is too long")
	}
	if len(s.Name) > 120 || len(s.Theatre) > 64 || len(s.Aircraft) > 64 ||
		len(s.Pilot) > 80 || len(s.Callsign) > 40 {
		return errors.New("a session field is too long")
	}
	if s.StartedAt <= 0 {
		s.StartedAt = now.UnixMilli()
	}

	p := &e.Pass
	p.WeaponKind = strings.ToLower(strings.TrimSpace(p.WeaponKind))
	kind, ok := weaponKinds[p.WeaponKind]
	if !ok {
		return fmt.Errorf("unknown weaponKind %q", p.WeaponKind)
	}
	p.WeaponKind = kind
	p.WeaponName = strings.TrimSpace(p.WeaponName)
	p.Aircraft = strings.TrimSpace(p.Aircraft)
	p.Pilot = strings.TrimSpace(p.Pilot)
	p.Callsign = strings.TrimSpace(p.Callsign)
	p.RangeName = strings.TrimSpace(p.RangeName)
	p.TargetName = strings.TrimSpace(p.TargetName)
	if len(p.WeaponName) > 120 || len(p.Aircraft) > 64 || len(p.Pilot) > 80 ||
		len(p.Callsign) > 40 || len(p.RangeName) > 80 || len(p.TargetName) > 120 {
		return errors.New("a pass field is too long")
	}
	if p.Aircraft == "" {
		p.Aircraft = s.Aircraft
	}
	if p.Pilot == "" {
		p.Pilot = s.Pilot
	}
	if p.Seq < 0 {
		return errors.New("seq must be positive")
	}
	if err := validCoord(p.TargetLat, p.TargetLng, "target"); err != nil {
		return err
	}
	if err := validCoord(p.ImpactLat, p.ImpactLng, "impact"); err != nil {
		return err
	}
	if math.IsNaN(p.DistanceM) || math.IsInf(p.DistanceM, 0) || p.DistanceM < 0 || p.DistanceM > 20000 {
		return fmt.Errorf("distanceM out of range: %v", p.DistanceM)
	}
	if math.IsNaN(p.BearingDeg) || math.IsInf(p.BearingDeg, 0) {
		return errors.New("bearingDeg is not a number")
	}
	p.BearingDeg = math.Mod(p.BearingDeg+360, 360)
	if math.IsNaN(p.HeadingDeg) || math.IsInf(p.HeadingDeg, 0) {
		return errors.New("headingDeg is not a number")
	}
	p.HeadingDeg = math.Mod(p.HeadingDeg+360, 360)
	if math.IsNaN(p.DiveAngleDeg) || p.DiveAngleDeg < -90 || p.DiveAngleDeg > 90 {
		return errors.New("diveAngleDeg out of range")
	}
	if math.IsNaN(p.AltReleaseM) || p.AltReleaseM < -200 || p.AltReleaseM > 30000 {
		return errors.New("altReleaseM out of range")
	}
	if math.IsNaN(p.IASReleaseMs) || p.IASReleaseMs < 0 || p.IASReleaseMs > 2000 {
		return errors.New("iasReleaseMs out of range")
	}

	p.Quality = NormalizeQuality(p.Quality)
	valid := true
	if p.Valid != nil {
		valid = *p.Valid
	}
	if kind == "gun" {
		if p.RoundsFired <= 0 {
			return errors.New("gun pass needs roundsFired > 0")
		}
		if p.RoundsHit < 0 || p.RoundsHit > p.RoundsFired {
			return errors.New("roundsHit must be between 0 and roundsFired")
		}
		p.HitPct = math.Round(float64(p.RoundsHit)/float64(p.RoundsFired)*1000) / 10
		if !valid {
			p.Quality = "miss"
		}
		if p.Quality == "" {
			p.Quality = QualityForAccuracy(p.HitPct)
		}
		if p.Valid == nil {
			valid = p.Quality != "miss"
		}
	} else {
		// Bomb and rocket passes are valid as soon as MOOSE scores them.
		valid = true
		if p.Quality == "" {
			p.Quality = QualityForDistance(p.DistanceM)
		}
	}
	p.Valid = &valid

	if math.IsNaN(p.HitPct) || p.HitPct < 0 || p.HitPct > 100 {
		return errors.New("hitPct out of range")
	}
	if p.RealTS <= 0 {
		p.RealTS = now.UnixMilli()
	}
	if math.IsNaN(p.MissionTimeS) || p.MissionTimeS < 0 {
		return errors.New("missionTimeS out of range")
	}
	return nil
}

func validCoord(lat, lng *float64, field string) error {
	if lat != nil {
		if math.IsNaN(*lat) || math.IsInf(*lat, 0) || *lat < -90 || *lat > 90 {
			return fmt.Errorf("%sLat out of range", field)
		}
	}
	if lng != nil {
		if math.IsNaN(*lng) || math.IsInf(*lng, 0) || *lng < -180 || *lng > 180 {
			return fmt.Errorf("%sLng out of range", field)
		}
	}
	return nil
}

// NormalizeQuality maps MOOSE's hit quality strings to the internal vocabulary.
func NormalizeQuality(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "shack", "excellent":
		return "excellent"
	case "good":
		return "good"
	case "fair", "average", "ineffective":
		return "fair"
	case "poor":
		return "poor"
	case "invalid", "miss":
		return "miss"
	default:
		return ""
	}
}

// QualityForDistance gives a fallback grade when MOOSE does not provide one.
func QualityForDistance(distanceM float64) string {
	switch {
	case distanceM <= 25:
		return "excellent"
	case distanceM <= 50:
		return "good"
	case distanceM <= 100:
		return "fair"
	case distanceM <= 200:
		return "poor"
	default:
		return "miss"
	}
}

// QualityForAccuracy grades a strafing pass from its hit percentage.
func QualityForAccuracy(percent float64) string {
	switch {
	case percent >= 80:
		return "excellent"
	case percent >= 60:
		return "good"
	case percent >= 40:
		return "fair"
	case percent > 0:
		return "poor"
	default:
		return "miss"
	}
}

// ToSession converts the wire session to the storage model.
func (e Envelope) ToSession() model.RangeSession {
	return model.RangeSession{
		UID:       e.Session.UID,
		Name:      e.Session.Name,
		Theatre:   e.Session.Theatre,
		Aircraft:  e.Session.Aircraft,
		PilotName: e.Session.Pilot,
		Callsign:  e.Session.Callsign,
		StartedAt: e.Session.StartedAt,
		Training:  e.Session.Training,
	}
}

// ToPass converts the wire pass to the storage model.
func (e Envelope) ToPass(sessionID int64) model.RangePass {
	p := e.Pass
	return model.RangePass{
		SessionID:    sessionID,
		Seq:          p.Seq,
		WeaponKind:   p.WeaponKind,
		WeaponName:   p.WeaponName,
		Aircraft:     p.Aircraft,
		PilotName:    p.Pilot,
		Callsign:     p.Callsign,
		RangeName:    p.RangeName,
		TargetName:   p.TargetName,
		TargetLat:    p.TargetLat,
		TargetLng:    p.TargetLng,
		ImpactLat:    p.ImpactLat,
		ImpactLng:    p.ImpactLng,
		DistanceM:    p.DistanceM,
		BearingDeg:   p.BearingDeg,
		HeadingDeg:   p.HeadingDeg,
		DiveAngleDeg: p.DiveAngleDeg,
		AltReleaseM:  p.AltReleaseM,
		IASReleaseMs: p.IASReleaseMs,
		SlantRangeM:  p.SlantRangeM,
		Quality:      p.Quality,
		RoundsFired:  p.RoundsFired,
		RoundsHit:    p.RoundsHit,
		HitPct:       p.HitPct,
		Valid:        p.Valid != nil && *p.Valid,
		MissionTimeS: p.MissionTimeS,
		RealTS:       p.RealTS,
	}
}
