package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"dcsmanager/internal/model"
)

// missionTrackResponse is the replay payload plus the settings the UI needs to
// explain an empty or truncated track.
type missionTrackResponse struct {
	Enabled        bool `json:"enabled"`
	RetentionHours int  `json:"retentionHours,omitempty"`
	model.MissionTrack
}

// handleMissionTrack serves the decimated replay track of one mission.
//
//	GET /api/missions/{id}/track?limit=4000&units=1,2
//
// limit is a global point budget (100-20000). units is an optional
// comma-separated list, used by the UI to fetch a selected unit in higher
// resolution.
func (s *Server) handleMissionTrack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET"})
		return
	}

	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/missions/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[1] != "track" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid mission id"})
		return
	}

	retentionHours := int(s.cfg.TrackRetention.Hours())
	if retentionHours <= 0 {
		retentionHours = 24
	}
	if s.db == nil {
		writeJSON(w, http.StatusOK, missionTrackResponse{
			Enabled:        false,
			RetentionHours: retentionHours,
			MissionTrack:   model.MissionTrack{Units: []model.TrackUnit{}},
		})
		return
	}

	limit := 4000
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid limit"})
			return
		}
		if parsed < 100 {
			parsed = 100
		}
		if parsed > 20000 {
			parsed = 20000
		}
		limit = parsed
	}

	var units []string
	if raw := strings.TrimSpace(r.URL.Query().Get("units")); raw != "" {
		for _, unit := range strings.Split(raw, ",") {
			unit = strings.TrimSpace(unit)
			if unit == "" {
				continue
			}
			if len(unit) > 100 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid unit id"})
				return
			}
			units = append(units, unit)
		}
		if len(units) > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "too many units (100 maximum)"})
			return
		}
	}

	track, err := s.db.MissionTrack(id, limit, units)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "mission not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if track.Units == nil {
		track.Units = []model.TrackUnit{}
	}
	if track.Losses == nil {
		track.Losses = []model.TrackLoss{}
	}
	writeJSON(w, http.StatusOK, missionTrackResponse{
		Enabled:        true,
		RetentionHours: retentionHours,
		MissionTrack:   track,
	})
}
