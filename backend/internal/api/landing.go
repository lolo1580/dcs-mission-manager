package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dcsmanager/internal/db"
	"dcsmanager/internal/landing"
	"dcsmanager/internal/srs"
)

// SetLanding installs the touchdown listener.
func (s *Server) SetLanding(l *landing.Listener) { s.landingIngest = l }

func (s *Server) landingReady(w http.ResponseWriter) bool {
	if s.db == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return false
	}
	return true
}

func landingFilterFrom(r *http.Request) db.LandingFilter {
	q := r.URL.Query()
	f := db.LandingFilter{
		Aircraft: strings.TrimSpace(q.Get("aircraft")),
		Pilot:    strings.TrimSpace(q.Get("pilot")),
		Airfield: strings.TrimSpace(q.Get("airfield")),
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil {
		f.Limit = n
	}
	parseTime := func(v string) int64 {
		if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
			return ms
		}
		if ts, err := time.Parse(time.RFC3339, v); err == nil {
			return ts.UnixMilli()
		}
		return 0
	}
	if v := q.Get("from"); v != "" {
		f.From = parseTime(v)
	}
	if v := q.Get("before"); v != "" {
		f.Before = parseTime(v)
	}
	if days, err := strconv.Atoi(q.Get("days")); err == nil && days > 0 {
		f.From = time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	}
	return f
}

func (s *Server) handleLandingOverview(w http.ResponseWriter, r *http.Request) {
	if !s.landingReady(w) {
		return
	}
	filter := landingFilterFrom(r)
	// The overview aggregates the whole period, not just the recent page.
	filter.Limit = 2000
	items, err := s.db.Landings(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":  true,
		"overview": landing.Summarize(items),
	})
}

func (s *Server) handleLandingRecent(w http.ResponseWriter, r *http.Request) {
	if !s.landingReady(w) {
		return
	}
	filter := landingFilterFrom(r)
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	items, err := s.db.Landings(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// The history is newest first, so the first row is the latest touchdown for
	// the same filters. An unfiltered query would show a Kutaisi landing while
	// the user filters on Batumi.
	var latestValue any
	if len(items) > 0 {
		latestValue = items[0]
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "landings": items, "latest": latestValue})
}

func (s *Server) handleLandingStatus(w http.ResponseWriter, _ *http.Request) {
	status := map[string]any{"enabled": s.landingIngest != nil}
	if s.landingIngest != nil {
		status["ingest"] = s.landingIngest.Stats()
	}
	writeJSON(w, http.StatusOK, status)
}

type landingSimulateRequest struct {
	SinkMps  *float64 `json:"sinkMps"`
	RollDeg  *float64 `json:"rollDeg"`
	PitchDeg *float64 `json:"pitchDeg"`
	SpeedMps *float64 `json:"speedMps"`
	Airfield string   `json:"airfield"`
	Aircraft string   `json:"aircraft"`
	Callsign string   `json:"callsign"`
	Bounced  bool     `json:"bounced"`
}

func (s *Server) handleLandingSimulate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if s.landingIngest == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "landing ingestion is disabled"})
		return
	}
	var req landingSimulateRequest
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
		return
	}
	if s.db != nil {
		defer func() { _, _ = s.db.PurgeSimulatedLandings() }()
	}

	value := func(p *float64, def float64) float64 {
		if p == nil {
			return def
		}
		return *p
	}
	uid := fmt.Sprintf("sim-landing-%d", time.Now().UnixNano())
	env := landing.Envelope{
		Type: "landing",
		Session: landing.SessionPayload{
			UID:       "sim-" + uid,
			Name:      "Landing Auto-test",
			Theatre:   "Caucasus",
			Aircraft:  defaultValue(req.Aircraft, "FA-18C_hornet"),
			Pilot:     "Cellar",
			Callsign:  defaultValue(req.Callsign, "Colt 1-1"),
			StartedAt: time.Now().UnixMilli(),
			Training:  true,
		},
		Landing: landing.LandingPayload{
			UID:      uid,
			Aircraft: defaultValue(req.Aircraft, "FA-18C_hornet"),
			Pilot:    "Cellar",
			Callsign: defaultValue(req.Callsign, "Colt 1-1"),
			Airfield: defaultValue(req.Airfield, "Kutaisi"),
			SinkMps:  value(req.SinkMps, 1.2),
			RollDeg:  value(req.RollDeg, 2),
			PitchDeg: value(req.PitchDeg, 8),
			SpeedMps: value(req.SpeedMps, 65),
			Bounced:  req.Bounced,
			RealTS:   time.Now().UnixMilli(),
		},
	}
	payload, err := json.Marshal(env)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	item, err := s.landingIngest.Ingest(payload)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"landing": item,
		"phrase":  srs.LandingPhrase(item, s.cfg.SRSLang),
	})
}
