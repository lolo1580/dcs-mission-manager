package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"dcsmanager/internal/model"
	"dcsmanager/internal/training"
)

type simulateRequest struct {
	Kind       string   `json:"kind"` // bomb or gun
	Aircraft   string   `json:"aircraft"`
	Callsign   string   `json:"callsign"`
	Weapon     string   `json:"weapon"`
	Quality    string   `json:"quality"`
	DistanceM  *float64 `json:"distanceM"`
	BearingDeg *float64 `json:"bearingDeg"`
	DiveAngle  *float64 `json:"diveAngleDeg"`
	AltitudeM  *float64 `json:"altitudeM"`
	SpeedKt    *float64 `json:"speedKt"`
	RoundsFire *int     `json:"roundsFired"`
	RoundsHit  *int     `json:"roundsHit"`
	Valid      *bool    `json:"valid"`
	BypassSRS  bool     `json:"bypassSrs"`
}

type simulateStage struct {
	Name       string `json:"name"`
	OK         bool   `json:"ok"`
	Skipped    bool   `json:"skipped,omitempty"`
	LatencyMs  int64  `json:"latencyMs"`
	Detail     string `json:"detail,omitempty"`
	TokensIn   int    `json:"tokensIn,omitempty"`
	TokensOut  int    `json:"tokensOut,omitempty"`
	AudioBytes int    `json:"audioBytes,omitempty"`
}

type simulateResponse struct {
	OK          bool               `json:"ok"`
	Kind        string             `json:"kind"`
	Session     model.RangeSession `json:"session"`
	Pass        model.RangePass    `json:"pass"`
	Stages      []simulateStage    `json:"stages"`
	Text        string             `json:"text,omitempty"`
	AudioBase64 string             `json:"audioBase64,omitempty"`
	AudioMime   string             `json:"audioMime,omitempty"`
	Error       string             `json:"error,omitempty"`
}

// handleRangeSimulate injects one realistic pass. By default it sends a real
// UDP datagram to the configured range listener, then waits for the row to
// appear in SQLite. If the socket is unavailable it falls back to the direct
// ingestion path and says so in the diagnostics.
func (s *Server) handleRangeSimulate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if s.rangeIngest == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "range ingestion is disabled"})
		return
	}
	var req simulateRequest
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind != "gun" && kind != "rocket" {
		kind = "bomb"
	}

	// Auto-test sessions are diagnostic only; remove the row and its AI audit
	// entry as soon as the response has been built.
	if s.db != nil {
		defer func() {
			if _, err := s.db.PurgeSimulatedRangeSessions(); err != nil {
				// The test itself succeeded; a cleanup failure only leaves rows
				// that the startup purge will remove next time.
				log.Printf("range: purge simulated session: %v", err)
			}
		}()
	}

	uid := fmt.Sprintf("sim-%d", time.Now().UnixNano())
	payload, session, pass, err := buildSimulationPayload(kind, uid, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	resp := simulateResponse{Kind: kind, Session: session, Pass: pass}
	ctx := r.Context()

	// 1. UDP transport (real datagram).
	udpStage := simulateStage{Name: "udp"}
	udpStart := time.Now()
	udpErr := s.sendRangeDatagram(ctx, payload)
	udpStage.LatencyMs = time.Since(udpStart).Milliseconds()
	udpStage.OK = udpErr == nil
	if udpErr != nil {
		udpStage.Detail = udpErr.Error()
	} else {
		udpStage.Detail = "datagram sent to " + s.rangeUDPAddr()
	}
	resp.Stages = append(resp.Stages, udpStage)

	// 2. Database: wait for the socket worker, or ingest directly when the
	// datagram could not be sent at all.
	dbStage := simulateStage{Name: "db"}
	dbStart := time.Now()
	if udpErr == nil {
		session, pass, err = s.waitForSimPass(ctx, uid, 3*time.Second)
	} else {
		session, pass, err = s.rangeIngest.Ingest(payload)
		if err == nil {
			udpStage.Detail += " (direct ingestion fallback)"
		}
	}
	dbStage.LatencyMs = time.Since(dbStart).Milliseconds()
	if err != nil {
		dbStage.Detail = err.Error()
		resp.Stages = append(resp.Stages, dbStage)
		resp.Error = "ingestion failed: " + err.Error()
		writeJSON(w, http.StatusBadGateway, resp)
		return
	}
	dbStage.OK = true
	dbStage.Detail = fmt.Sprintf("pass #%d stored", pass.ID)
	resp.Stages = append(resp.Stages, dbStage)
	resp.Session, resp.Pass = session, pass

	// 3. LiteLLM comment.
	if s.rangeIngest.AIEnabled() {
		llmStage := simulateStage{Name: "llm"}
		start := time.Now()
		enriched, comment, aiErr := s.rangeIngest.Enrich(ctx, session, pass)
		llmStage.LatencyMs = time.Since(start).Milliseconds()
		if aiErr != nil {
			llmStage.Detail = aiErr.Error()
		} else {
			pass = enriched
			resp.Pass = pass
			resp.Text = comment.Text
			llmStage.OK = true
			llmStage.Detail = comment.Text
			llmStage.TokensIn = comment.TokensIn
			llmStage.TokensOut = comment.TokensOut
		}
		resp.Stages = append(resp.Stages, llmStage)
	} else {
		resp.Stages = append(resp.Stages, simulateStage{
			Name: "llm", Skipped: true, Detail: "AI commenter is disabled",
		})
	}

	// 4. TTS + 5. SRS.
	if s.srs == nil {
		resp.Stages = append(resp.Stages,
			simulateStage{Name: "tts", Detail: "SRS controller is not configured"},
			simulateStage{Name: "srs", Skipped: true, Detail: "SRS controller is not configured"},
		)
	} else {
		trace := s.srs.SpeakSync(ctx, session, pass, req.BypassSRS)
		if trace.Text != "" {
			resp.Text = trace.Text
		}
		ttsStage := simulateStage{Name: "tts", LatencyMs: trace.TTSLatencyMs, AudioBytes: trace.AudioBytes}
		if trace.TTSError != "" {
			ttsStage.Detail = trace.TTSError
		} else if trace.AudioBytes > 0 {
			ttsStage.OK = true
			ttsStage.Detail = fmt.Sprintf("%d bytes of %s", trace.AudioBytes, trace.AudioMime)
		} else if trace.TTS == "native" {
			ttsStage.Skipped = true
			ttsStage.Detail = "native voice delegated to the Windows SRS agent"
		} else {
			ttsStage.Detail = "no audio produced"
		}
		srsStage := simulateStage{Name: "srs", LatencyMs: trace.SRSLatencyMs}
		if trace.TTSError != "" {
			// Never report SRS success when the voice stage produced no audio.
			srsStage.Skipped = true
			srsStage.Detail = "not attempted: TTS failed"
		} else if trace.Skipped {
			srsStage.Skipped = true
			srsStage.Detail = trace.SRSDetail
		} else if trace.SRSError != "" {
			srsStage.Detail = trace.SRSError
		} else {
			srsStage.OK = true
			srsStage.Detail = trace.SRSDetail
		}
		resp.Stages = append(resp.Stages, ttsStage, srsStage)
		if len(trace.Audio) > 0 {
			resp.AudioBase64 = base64.StdEncoding.EncodeToString(trace.Audio)
			resp.AudioMime = trace.AudioMime
		}
	}
	resp.OK = pass.ID > 0
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) rangeUDPAddr() string {
	return s.cfg.RangeUDPAddr
}

func (s *Server) sendRangeDatagram(ctx context.Context, payload []byte) error {
	addr := strings.TrimSpace(s.cfg.RangeUDPAddr)
	if addr == "" {
		return errors.New("DCSMANAGER_RANGE_UDP_ADDR is empty")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "udp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
	_, err = conn.Write(payload)
	return err
}

func (s *Server) waitForSimPass(ctx context.Context, uid string, timeout time.Duration) (model.RangeSession, model.RangePass, error) {
	if s.db == nil {
		return model.RangeSession{}, model.RangePass{}, errors.New("database is disabled")
	}
	deadline := time.Now().Add(timeout)
	for {
		session, err := s.db.RangeSessionByUID(uid)
		if err == nil {
			passes, perr := s.db.RangePassesForSession(session.ID, 10)
			if perr == nil && len(passes) > 0 {
				return session, passes[0], nil
			}
		}
		if time.Now().After(deadline) {
			return model.RangeSession{}, model.RangePass{}, fmt.Errorf("pass %s was not persisted within %s", uid, timeout)
		}
		select {
		case <-ctx.Done():
			return model.RangeSession{}, model.RangePass{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func buildSimulationPayload(kind, uid string, req simulateRequest) ([]byte, model.RangeSession, model.RangePass, error) {
	now := time.Now().UnixMilli()
	aircraft := defaultValue(req.Aircraft, "FA-18C_hornet")
	callsign := defaultValue(req.Callsign, "Colt 1-1")
	weapon := defaultValue(req.Weapon, "Mk-82")
	lat, lng := 42.3, 41.7
	session := model.RangeSession{
		UID:       uid,
		Name:      "Auto-test",
		Theatre:   "Caucasus",
		Aircraft:  aircraft,
		Training:  true,
		PilotName: "Cellar",
		Callsign:  callsign,
		StartedAt: now,
	}
	pass := model.RangePass{
		Seq:        1,
		WeaponKind: kind,
		WeaponName: weapon,
		Aircraft:   aircraft,
		PilotName:  "Cellar",
		Callsign:   callsign,
		RangeName:  "Auto-test",
		TargetName: "Target Auto",
		TargetLat:  &lat,
		TargetLng:  &lng,
		RealTS:     now,
	}
	payload := training.Envelope{
		Type: "range_pass",
		Session: training.SessionPayload{
			UID:       session.UID,
			Name:      session.Name,
			Theatre:   session.Theatre,
			Aircraft:  session.Aircraft,
			Pilot:     session.PilotName,
			Callsign:  session.Callsign,
			StartedAt: session.StartedAt,
			Training:  true,
		},
	}
	if kind == "gun" {
		fired := 120
		hits := 48
		if req.RoundsFire != nil {
			fired = *req.RoundsFire
		}
		if req.RoundsHit != nil {
			hits = *req.RoundsHit
		}
		valid := true
		if req.Valid != nil {
			valid = *req.Valid
		}
		pass.RoundsFired = fired
		pass.RoundsHit = hits
		pass.Valid = valid
		payload.Pass = training.PassPayload{
			Seq:         1,
			WeaponKind:  "gun",
			WeaponName:  defaultValue(req.Weapon, "canon"),
			Aircraft:    aircraft,
			Pilot:       "Cellar",
			Callsign:    callsign,
			RangeName:   "Auto-test",
			TargetName:  "Target Auto",
			TargetLat:   &lat,
			TargetLng:   &lng,
			RoundsFired: fired,
			RoundsHit:   hits,
			Valid:       &valid,
			RealTS:      now,
		}
	} else {
		weaponKind := "bomb"
		defaultWeapon := "Mk-82"
		if kind == "rocket" {
			weaponKind = "rocket"
			defaultWeapon = "S-8"
		}
		weapon = defaultValue(req.Weapon, defaultWeapon)
		pass.WeaponName = weapon
		pass.WeaponKind = weaponKind
		distance := 12.0
		bearing := 60.0
		dive := -32.0
		altitude := 1000.0
		speedKt := 430.0
		if req.DistanceM != nil {
			distance = *req.DistanceM
		}
		if req.BearingDeg != nil {
			bearing = *req.BearingDeg
		}
		if req.DiveAngle != nil {
			dive = *req.DiveAngle
		}
		if req.AltitudeM != nil {
			altitude = *req.AltitudeM
		}
		if req.SpeedKt != nil {
			speedKt = *req.SpeedKt
		}
		quality := defaultValue(strings.ToUpper(req.Quality), "EXCELLENT")
		impactLat, impactLng := offsetCoordinate(lat, lng, bearing, distance)
		pass.DistanceM = distance
		pass.BearingDeg = bearing
		pass.HeadingDeg = 0
		pass.DiveAngleDeg = dive
		pass.AltReleaseM = altitude
		pass.IASReleaseMs = speedKt * 0.514444
		pass.Quality = strings.ToLower(quality)
		payload.Pass = training.PassPayload{
			Seq:          1,
			WeaponKind:   weaponKind,
			WeaponName:   weapon,
			Aircraft:     aircraft,
			Pilot:        "Cellar",
			Callsign:     callsign,
			RangeName:    "Auto-test",
			TargetName:   "Target Auto",
			TargetLat:    &lat,
			TargetLng:    &lng,
			ImpactLat:    &impactLat,
			ImpactLng:    &impactLng,
			DistanceM:    distance,
			BearingDeg:   bearing,
			HeadingDeg:   0,
			DiveAngleDeg: dive,
			AltReleaseM:  altitude,
			IASReleaseMs: speedKt * 0.514444,
			Quality:      quality,
			RealTS:       now,
		}
	}
	body, err := json.Marshal(payload)
	return body, session, pass, err
}

func defaultValue(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func offsetCoordinate(lat, lng, bearing, distance float64) (float64, float64) {
	rad := bearing * math.Pi / 180
	return lat + distance*math.Cos(rad)/111320,
		lng + distance*math.Sin(rad)/(111320*math.Max(0.1, math.Cos(lat*math.Pi/180)))
}
