package api

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dcsmanager/internal/db"
	"dcsmanager/internal/model"
	"dcsmanager/internal/training"
)

// SetRange installs the training-range ingestion listener. It is nil when the
// feature is disabled or when the manager runs in server mode.
func (s *Server) SetRange(l *training.Listener) { s.rangeIngest = l }

// rangeReady reports whether range storage is available.
func (s *Server) rangeReady(w http.ResponseWriter) bool {
	if s.db == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return false
	}
	return true
}

// rangeFilterFrom parses the shared aircraft/weapon/pilot/period filters.
func rangeFilterFrom(r *http.Request) db.RangeFilter {
	q := r.URL.Query()
	f := db.RangeFilter{
		Aircraft:   strings.TrimSpace(q.Get("aircraft")),
		WeaponKind: strings.ToLower(strings.TrimSpace(q.Get("weapon"))),
		Pilot:      strings.TrimSpace(q.Get("pilot")),
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil {
		f.Limit = n
	}
	if v := q.Get("from"); v != "" {
		if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.From = ms
		} else if ts, err := time.Parse(time.RFC3339, v); err == nil {
			f.From = ts.UnixMilli()
		}
	}
	if v := q.Get("before"); v != "" {
		if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.Before = ms
		} else if ts, err := time.Parse(time.RFC3339, v); err == nil {
			f.Before = ts.UnixMilli()
		}
	}
	if days, err := strconv.Atoi(q.Get("days")); err == nil && days > 0 {
		f.From = time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	}
	return f
}

func (s *Server) handleRangeOverview(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	passes, err := s.db.RangePasses(rangeFilterFrom(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":  true,
		"overview": training.Summarize(passes),
	})
}

func (s *Server) handleRangeCEP(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	passes, err := s.db.RangePasses(rangeFilterFrom(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	groupBy := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("groupBy")))
	if groupBy != "weapon" && groupBy != "pilot" {
		groupBy = "aircraft"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true,
		"groupBy": groupBy,
		"groups":  training.GroupCEP(passes, groupBy),
	})
}

func (s *Server) handleRangeSessions(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	sessions, err := s.db.RangeSessions(limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "sessions": sessions})
}

func (s *Server) handleRangeSession(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	uid := strings.TrimPrefix(r.URL.Path, "/api/range/sessions/")
	uid = strings.TrimSpace(uid)
	if uid == "" {
		http.NotFound(w, r)
		return
	}
	session, err := s.db.RangeSessionByUID(uid)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	passes, err := s.db.RangePassesForSession(session.ID, 2000)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true,
		"session": session,
		"passes":  passes,
	})
}

func (s *Server) handleRangePasses(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	filter := rangeFilterFrom(r)
	if filter.Limit <= 0 {
		filter.Limit = 100
	}
	passes, err := s.db.RangePasses(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "passes": passes})
}

func (s *Server) handleRangeBias(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	passes, err := s.db.RangePasses(rangeFilterFrom(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "bias": training.AnalyzeBias(passes)})
}

func (s *Server) handleRangeDebrief(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	passes, err := s.db.RangePasses(rangeFilterFrom(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	overview := training.Summarize(passes)
	bias := training.AnalyzeBias(passes)
	lang := strings.TrimSpace(r.URL.Query().Get("lang"))
	if lang == "" {
		lang = "fr"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":  true,
		"lang":     lang,
		"text":     training.Debrief(overview, bias, lang),
		"overview": overview,
		"bias":     bias,
	})
}

func (s *Server) handleRangeAIUsage(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	since := int64(0)
	if days, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && days > 0 {
		since = time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	}
	usage, err := s.db.RangeAIUsage(since)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "usage": usage})
}

// handleRangeLastSession powers the MCP debrief_last_session tool and the
// "last session" shortcut in the UI.
func (s *Server) handleRangeLastSession(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	session, err := s.db.LatestRangeSession()
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no range session recorded"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	passes, err := s.db.RangePassesForSession(session.ID, 2000)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	overview := training.Summarize(passes)
	bias := training.AnalyzeBias(passes)
	lang := strings.TrimSpace(r.URL.Query().Get("lang"))
	if lang == "" {
		lang = "fr"
	}
	usage, _ := s.db.RangeAIUsage(session.StartedAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":  true,
		"session":  session,
		"passes":   passes,
		"overview": overview,
		"bias":     bias,
		"text":     training.Debrief(overview, bias, lang),
		"aiUsage":  usage,
	})
}

func (s *Server) handleRangeStatus(w http.ResponseWriter, _ *http.Request) {
	status := map[string]any{"enabled": s.rangeIngest != nil}
	if s.rangeIngest != nil {
		status["ingest"] = s.rangeIngest.Stats()
	}
	writeJSON(w, http.StatusOK, status)
}

// handleRangeIngest is the HTTP fallback used by tools and tests. It goes
// through the same validation and persistence path as UDP.
func (s *Server) handleRangeIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if s.rangeIngest == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "range ingestion is disabled"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	payload, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	session, pass, err := s.rangeIngest.Ingest(payload)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"sessionId": session.ID,
		"pass":      pass,
	})
}

// handleRangeMission returns the accuracy counters recorded during one mission,
// whatever its type (training, free flight, real sortie). The counters are the
// same CEP and bias as the range page; a mission without scored passes returns
// an empty overview.
func (s *Server) handleRangeMission(w http.ResponseWriter, r *http.Request) {
	if !s.rangeReady(w) {
		return
	}
	idText := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/range/mission/"), "/")
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid mission id"})
		return
	}
	passes, err := func() ([]model.RangePass, error) {
		database, ok := s.db.(*db.DB)
		if !ok {
			return nil, nil
		}
		return database.RangePassesForMission(id, 5000)
	}()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":  true,
		"overview": training.Summarize(passes),
		"bias":     training.AnalyzeBias(passes),
	})
}
