package api

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"dcsmanager/internal/aerodrome"
	"dcsmanager/internal/flightplan"
	"dcsmanager/internal/missiongen"
)

type missionTargetRequest struct {
	Name     string  `json:"name"`
	Lat      float64 `json:"lat"`
	Lng      float64 `json:"lng"`
	GoodHitM float64 `json:"goodHitM"`
}

type missionRequest struct {
	Name      string                 `json:"name"`
	Theatre   string                 `json:"theatre"`
	Aircraft  string                 `json:"aircraft"`
	Airfield  string                 `json:"airfield"`
	Training  bool                   `json:"training"`
	AltitudeM float64                `json:"altitudeM"`
	SpeedMps  float64                `json:"speedMps"`
	RadiusM   float64                `json:"radiusM"`
	RangeName string                 `json:"rangeName"`
	Targets   []missionTargetRequest `json:"targets"`
}

type missionResponse struct {
	OK      bool              `json:"ok"`
	Mission missiongen.Result `json:"mission"`
	Plan    flightplan.Plan   `json:"plan,omitempty"`
}

func (s *Server) handleMissionAirfields(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET required"})
		return
	}
	if s.aerodromes == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "airfield catalogue is unavailable"})
		return
	}
	theatre := strings.TrimSpace(r.URL.Query().Get("theatre"))
	theatres := s.aerodromes.Theatres()
	sort.Strings(theatres)
	var list []aerodrome.Aerodrome
	if theatre != "" {
		if canonical := canonicalTheatre(theatres, theatre); canonical != "" {
			list = s.aerodromes.ByTheatre(canonical)
		}
	} else {
		for _, th := range theatres {
			list = append(list, s.aerodromes.ByTheatre(th)...)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"theatres":  theatres,
		"airfields": list,
	})
}

func (s *Server) handleMissionPlans(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET required"})
		return
	}
	if s.db == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "plans": []any{}})
		return
	}
	plans, err := s.db.FlightPlans(50)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	for i := range plans {
		plans[i].Notes = publicPlanNotes(plans[i].Notes)
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "plans": plans})
}

func (s *Server) handleMissionGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if s.db == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database is unavailable"})
		return
	}
	if s.aerodromes == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "airfield catalogue is unavailable"})
		return
	}
	if strings.TrimSpace(s.cfg.SavedGames) == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Saved Games folder is not configured"})
		return
	}
	var req missionRequest
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Theatre = strings.TrimSpace(req.Theatre)
	req.Aircraft = strings.TrimSpace(req.Aircraft)
	req.Airfield = strings.TrimSpace(req.Airfield)
	req.RangeName = strings.TrimSpace(req.RangeName)
	if req.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	if len([]rune(req.Name)) > 120 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is too long"})
		return
	}
	if req.Theatre == "" {
		req.Theatre = "Caucasus"
	}
	if canonical := canonicalTheatre(s.aerodromes.Theatres(), req.Theatre); canonical != "" {
		req.Theatre = canonical
	}
	if req.Aircraft == "" {
		req.Aircraft = "FA-18C_hornet"
	}
	if !strings.EqualFold(req.Aircraft, "FA-18C_hornet") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the embedded template currently supports FA-18C_hornet only"})
		return
	}
	req.Aircraft = "FA-18C_hornet"
	if req.RangeName == "" {
		req.RangeName = "DCS Manager Range"
	}
	if req.AltitudeM <= 0 {
		req.AltitudeM = 2500
	}
	if req.SpeedMps <= 0 {
		req.SpeedMps = 180
	}
	if req.RadiusM <= 0 {
		req.RadiusM = 5000
	}
	if req.RadiusM < 200 || req.RadiusM > 50000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "radiusM must be between 200 and 50000"})
		return
	}
	if req.Training && len(req.Targets) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a training mission needs at least one target"})
		return
	}
	if len(req.Targets) > 24 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at most 24 targets are supported"})
		return
	}
	targets := make([]missiongen.Target, 0, len(req.Targets))
	for i, target := range req.Targets {
		target.Name = strings.TrimSpace(target.Name)
		if target.Name == "" {
			target.Name = fmt.Sprintf("Target %d", i+1)
		}
		if target.Lat < -90 || target.Lat > 90 || target.Lng < -180 || target.Lng > 180 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("target %d has invalid coordinates", i+1)})
			return
		}
		if target.GoodHitM < 0 || target.GoodHitM > 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("target %d has an invalid goodHitM", i+1)})
			return
		}
		targets = append(targets, missiongen.Target{
			Name: target.Name, Lat: target.Lat, Lng: target.Lng, GoodHitM: target.GoodHitM,
		})
	}
	airfield, ok := resolveAirfield(s.aerodromes, req.Theatre, req.Airfield)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": fmt.Sprintf("airfield %q not found in %s", req.Airfield, req.Theatre)})
		return
	}
	centerLat, centerLng := airfield.Lat, airfield.Lng
	if len(targets) > 0 {
		centerLat, centerLng = 0, 0
		for _, target := range targets {
			centerLat += target.Lat
			centerLng += target.Lng
		}
		centerLat /= float64(len(targets))
		centerLng /= float64(len(targets))
	}
	moosePath := s.moosePath()
	moose := ""
	if moosePath != "" {
		if raw, err := os.ReadFile(moosePath); err == nil {
			moose = string(raw)
		}
	}
	altitude := req.AltitudeM
	if altitude < airfield.ElevationM+500 {
		altitude = airfield.ElevationM + 1500
	}
	result, err := missiongen.Generate(missiongen.Params{
		Name:       req.Name,
		Theatre:    req.Theatre,
		Aircraft:   req.Aircraft,
		Airfield:   airfield.Name,
		StartLat:   airfield.Lat,
		StartLng:   airfield.Lng,
		AltitudeM:  altitude,
		SpeedMps:   req.SpeedMps,
		Targets:    targets,
		CenterLat:  centerLat,
		CenterLng:  centerLng,
		RadiusM:    req.RadiusM,
		RangeName:  req.RangeName,
		Training:   req.Training,
		MooseLua:   moose,
		MissionDir: filepath.Join(s.cfg.SavedGames, "Missions"),
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	plan := flightplan.Plan{
		Name:        req.Name,
		Aircraft:    req.Aircraft,
		Departure:   airfield.Name,
		Arrival:     airfield.Name,
		CruiseAltFt: int(math.Round(altitude * 3.28084)),
		CruiseTASKt: int(math.Round(req.SpeedMps * 1.94384)),
		FuelBurnPPH: 6000,
		ReserveMin:  20,
		FlightRules: "VFR",
		Notes:       missionPlanNotes(result, req),
		Visibility:  "private",
	}
	plan.Route = append(plan.Route, waypointFromAirfield(airfield))
	if req.Training {
		plan.Route = append(plan.Route, flightplan.Waypoint{
			Ident: "RANGE", Name: req.RangeName, Kind: "user", Lat: centerLat, Lon: centerLng,
		})
		plan.Route = append(plan.Route, waypointFromAirfield(airfield))
	}
	saved, err := s.db.SaveFlightPlan(plan)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "mission written but flight plan could not be saved: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, missionResponse{OK: true, Mission: result, Plan: saved})
}

func (s *Server) moosePath() string {
	if configured := s.mcpMooseLuaValue(); configured != "" {
		return configured
	}
	if strings.TrimSpace(s.cfg.MooseLua) != "" {
		return s.cfg.MooseLua
	}
	if strings.TrimSpace(s.cfg.SavedGames) == "" && strings.TrimSpace(s.cfg.DCSInstall) == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(s.cfg.SavedGames, "Scripts", "Moose.lua"),
		filepath.Join(s.cfg.SavedGames, "Mods", "Tech", "Moose", "Moose.lua"),
		filepath.Join(s.cfg.DCSInstall, "Mods", "Tech", "Moose", "Moose.lua"),
		filepath.Join(s.cfg.DCSInstall, "Scripts", "Moose.lua"),
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func canonicalTheatre(theatres []string, wanted string) string {
	for _, theatre := range theatres {
		if strings.EqualFold(theatre, strings.TrimSpace(wanted)) {
			return theatre
		}
	}
	return ""
}

func resolveAirfield(c *aerodrome.Catalog, theatre, name string) (aerodrome.Aerodrome, bool) {
	canonical := canonicalTheatre(c.Theatres(), theatre)
	if canonical == "" {
		return aerodrome.Aerodrome{}, false
	}
	list := c.ByTheatre(canonical)
	needle := strings.ToLower(strings.TrimSpace(name))
	if needle == "" {
		return aerodrome.Aerodrome{}, false
	}
	for _, a := range list {
		if a.Lat == 0 && a.Lng == 0 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(a.ID), needle) ||
			strings.EqualFold(strings.TrimSpace(a.ICAOCode), needle) ||
			strings.EqualFold(strings.TrimSpace(a.Name), needle) {
			return a, true
		}
	}
	for _, a := range list {
		if a.Lat == 0 && a.Lng == 0 {
			continue
		}
		if strings.Contains(strings.ToLower(a.Name), needle) || strings.Contains(strings.ToLower(a.ID), needle) {
			return a, true
		}
	}
	return aerodrome.Aerodrome{}, false
}

func waypointFromAirfield(a aerodrome.Aerodrome) flightplan.Waypoint {
	return flightplan.Waypoint{
		Ident: a.ID, Name: a.Name, Kind: "airport", ICAO: a.ICAOCode, Source: "dcs",
		Lat: a.Lat, Lon: a.Lng, ElevationFt: int(math.Round(a.ElevationM * 3.28084)),
	}
}

// publicPlanNotes removes personal paths and duplicate warnings from plans
// created by older builds before they are shown in the UI or exposed by MCP.
func publicPlanNotes(notes string) string {
	lines := strings.Split(notes, "\n")
	out := make([]string, 0, len(lines))
	seenWarning := false
	for _, line := range lines {
		if strings.HasPrefix(line, "Mission file: ") {
			path := strings.TrimSpace(strings.TrimPrefix(line, "Mission file: "))
			if absoluteMissionPath(path) {
				line = "Mission file: " + missionBaseName(path)
			}
		}
		if strings.HasPrefix(line, "Warning: ") {
			if seenWarning {
				continue
			}
			seenWarning = true
		}
		out = append(out, line)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

// absoluteMissionPath recognises Linux and Windows paths independently of the
// host OS. The server may run in a Linux container while its plan notes still
// carry a Windows path produced by the desktop.
func missionBaseName(p string) string {
	return path.Base(strings.ReplaceAll(p, `\`, "/"))
}

func absoluteMissionPath(path string) bool {
	if filepath.IsAbs(path) {
		return true
	}
	if strings.HasPrefix(path, "/") || strings.HasPrefix(path, `\\`) {
		return true
	}
	if len(path) >= 3 {
		c := path[0]
		if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) && path[1] == ':' && (path[2] == '\\' || path[2] == '/') {
			return true
		}
	}
	return false
}

func missionPlanNotes(result missiongen.Result, req missionRequest) string {
	var b strings.Builder
	b.WriteString("Generated by DCS Manager\n")
	// Keep the plan note free of the user's profile path; the full path stays in
	// the API result for the agent, but the Flights tooltip only shows the file.
	b.WriteString("Mission file: " + filepath.Base(result.Path) + "\n")
	if req.Training {
		b.WriteString(fmt.Sprintf("Range: %s, %d target(s), radius %.0f m\n", req.RangeName, len(req.Targets), req.RadiusM))
	}
	if result.Warning != "" {
		b.WriteString("Warning: " + result.Warning + "\n")
	}
	return b.String()
}
