package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"dcsmanager/internal/checklist"
)

// handleChecklists serves the checklist collection and one checklist by uid.
//
// Uids are used in URLs rather than integer ids so that an export can be
// imported on another database, and a later synchronisation has a stable key.
func (s *Server) handleChecklists(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "checklists": []any{}})
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/checklists"), "/")
	if path == "" {
		switch r.Method {
		case http.MethodGet:
			s.listChecklists(w, r)
		case http.MethodPost:
			s.saveChecklist(w, r, "")
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or POST"})
		}
		return
	}
	// /api/checklists/prefs is a collection endpoint, not a checklist uid.
	if path == "prefs" {
		switch r.Method {
		case http.MethodGet:
			s.listChecklistPrefs(w, r)
		case http.MethodPut, http.MethodPost:
			s.saveChecklistPrefs(w, r)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or PUT"})
		}
		return
	}
	if strings.HasSuffix(path, "/runs") {
		uid := strings.TrimSuffix(path, "/runs")
		if uid == "" || strings.Contains(uid, "/") {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			s.listChecklistRuns(w, r, uid)
		case http.MethodPost:
			s.saveChecklistRun(w, r, uid)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or POST"})
		}
		return
	}
	uid := path
	switch r.Method {
	case http.MethodGet:
		s.getChecklist(w, r, uid)
	case http.MethodPut, http.MethodPost:
		s.saveChecklist(w, r, uid)
	case http.MethodDelete:
		s.deleteChecklist(w, r, uid)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET, PUT or DELETE"})
	}
}

func (s *Server) listChecklists(w http.ResponseWriter, r *http.Request) {
	ownerID, admin := s.documentScope(r)
	list, err := s.db.ChecklistsFor(ownerID, admin, 200)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if list == nil {
		list = []checklist.Checklist{}
	}
	runs, err := s.db.LatestChecklistRuns(ownerID, admin, 500)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if runs == nil {
		runs = []checklist.Run{}
	}
	prefs, err := s.db.ChecklistPrefs(ownerID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if prefs == nil {
		prefs = []checklist.Pref{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":    true,
		"checklists": list,
		"latestRuns": runs,
		"prefs":      prefs,
		"count":      len(list),
	})
}

func (s *Server) getChecklist(w http.ResponseWriter, r *http.Request, uid string) {
	ownerID, admin := s.documentScope(r)
	c, err := s.db.ChecklistFor(uid, ownerID, admin)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "checklist not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) saveChecklist(w http.ResponseWriter, r *http.Request, uid string) {
	ownerID, admin := s.documentScope(r)
	var c checklist.Checklist
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&c); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed checklist"})
		return
	}
	if uid != "" {
		c.UID = uid
	}
	// The collection POST also accepts a full checklist with a uid. Never trust
	// that uid for writes: look up the real owner, including soft-deleted rows,
	// and enforce the same rule as the /{uid} route.
	if c.UID != "" {
		existingOwner, found, err := s.db.ChecklistOwner(c.UID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if found && !canEditDocument(ownerID, admin, existingOwner) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the owner can edit this checklist"})
			return
		}
	}
	if err := checklist.Normalize(&c, true); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	saved, err := s.db.SaveChecklistFor(ownerID, c)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) deleteChecklist(w http.ResponseWriter, r *http.Request, uid string) {
	ownerID, admin := s.documentScope(r)
	existing, err := s.db.ChecklistFor(uid, ownerID, admin)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "checklist not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if !canEditDocument(ownerID, admin, existing.OwnerID) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the owner can delete this checklist"})
		return
	}
	if err := s.db.DeleteChecklistFor(uid, ownerID, admin); errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "checklist not found"})
		return
	} else if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": uid})
}

// listChecklistPrefs returns the account's favourites and explicit order.
//
//	GET /api/checklists/prefs
func (s *Server) listChecklistPrefs(w http.ResponseWriter, r *http.Request) {
	ownerID, _ := s.documentScope(r)
	prefs, err := s.db.ChecklistPrefs(ownerID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if prefs == nil {
		prefs = []checklist.Pref{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"prefs": prefs, "count": len(prefs)})
}

// saveChecklistPrefs upserts a batch of favourites/positions.
//
//	PUT /api/checklists/prefs
func (s *Server) saveChecklistPrefs(w http.ResponseWriter, r *http.Request) {
	ownerID, _ := s.documentScope(r)
	var body struct {
		Prefs []checklist.Pref `json:"prefs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed preferences"})
		return
	}
	if len(body.Prefs) > 500 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "too many preferences (500 maximum)"})
		return
	}
	prefs, err := s.db.SaveChecklistPrefs(ownerID, body.Prefs)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"prefs": prefs, "count": len(prefs)})
}

// listChecklistRuns returns the shared execution history of one checklist.
//
//	GET /api/checklists/{uid}/runs?limit=20
func (s *Server) listChecklistRuns(w http.ResponseWriter, r *http.Request, uid string) {
	ownerID, admin := s.documentScope(r)
	if _, err := s.db.ChecklistFor(uid, ownerID, admin); errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "checklist not found"})
		return
	} else if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid limit"})
			return
		}
		if parsed < 1 {
			parsed = 1
		}
		if parsed > 200 {
			parsed = 200
		}
		limit = parsed
	}
	runs, err := s.db.ChecklistRunsFor(uid, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if runs == nil {
		runs = []checklist.Run{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "count": len(runs)})
}

// saveChecklistRun appends one finished execution.
//
//	POST /api/checklists/{uid}/runs
func (s *Server) saveChecklistRun(w http.ResponseWriter, r *http.Request, uid string) {
	ownerID, admin := s.documentScope(r)
	if _, err := s.db.ChecklistFor(uid, ownerID, admin); errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "checklist not found"})
		return
	} else if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	var run checklist.Run
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&run); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed run"})
		return
	}
	run.ChecklistUID = uid
	if err := checklist.NormalizeRun(&run); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	saved, err := s.db.SaveChecklistRunFor(ownerID, admin, checklistOwnerName(r), run)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// checklistOwnerName is the display name stored with a run. On the desktop
// there is no account, so the run simply has no owner.
func checklistOwnerName(r *http.Request) string {
	user, ok := currentUser(r)
	if !ok {
		return ""
	}
	if strings.TrimSpace(user.DisplayName) != "" {
		return strings.TrimSpace(user.DisplayName)
	}
	return user.Username
}
