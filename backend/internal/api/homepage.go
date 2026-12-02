package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"dcsmanager/internal/auth"
	"dcsmanager/internal/db"
	"dcsmanager/internal/stats"
)

// homepageSummary is the flat payload consumed by a Homepage customapi widget.
// Every field is deliberately simple to map in YAML.
type homepageSummary struct {
	Status        string `json:"status"`
	Version       string `json:"version"`
	Mode          string `json:"mode"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
	Flights       int    `json:"flights"`
	Pilots        int    `json:"pilots"`
	Lessons       int    `json:"lessons"`
	Fiches        int    `json:"fiches"`
	Quizzes       int    `json:"quizzes"`
	Members       int    `json:"members"`
	TopPilot      string `json:"topPilot"`
	TopPoints     int    `json:"topPoints"`
	LastFlight    string `json:"lastFlight"`
	LastFlightAt  int64  `json:"lastFlightAt"`
	UpdatedAt     int64  `json:"updatedAt"`
}

type homepageWindow struct {
	start time.Time
	count int
}

const (
	homepageCacheFor = 30 * time.Second
	homepagePerMin   = 60
)

// handleHomepage serves the read-only dashboard summary. It is available in
// server mode only and requires a homepage:read token; a session cookie is not
// accepted. The answer is cached for 30 seconds, so several widgets cost one
// set of queries.
func (s *Server) handleHomepage(w http.ResponseWriter, r *http.Request) {
	if s.Mode() != "server" || s.auth == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET"})
		return
	}
	principal, ok := s.homepagePrincipal(w, r)
	if !ok {
		return
	}
	now := time.Now()
	if !s.homepageAllow(principal.TokenID, now) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many requests for this token"})
		return
	}
	body := s.homepageSummary(now)
	_ = s.auth.Audit(principal.User.ID, "homepage.read", fmt.Sprintf("token=%d", principal.TokenID))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) homepagePrincipal(w http.ResponseWriter, r *http.Request) (auth.TokenPrincipal, bool) {
	token := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if token == "" {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if strings.HasPrefix(header, prefix) {
			token = strings.TrimSpace(strings.TrimPrefix(header, prefix))
		}
	}
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "X-API-Key or Authorization: Bearer is required"})
		return auth.TokenPrincipal{}, false
	}
	principal, err := s.auth.APITokenPrincipal(auth.HashToken(token), time.Now().UnixMilli())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired API token"})
		return auth.TokenPrincipal{}, false
	}
	_ = s.auth.TouchAPIToken(auth.HashToken(token))
	if principal.Kind != auth.TokenKindHomepage || !principal.HasScope(auth.ScopeHomepageRead) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "this token cannot read the Homepage summary"})
		return auth.TokenPrincipal{}, false
	}
	return principal, true
}

func (s *Server) homepageAllow(tokenID int64, now time.Time) bool {
	s.homepageMu.Lock()
	defer s.homepageMu.Unlock()
	if s.homepageRate == nil {
		s.homepageRate = make(map[int64]*homepageWindow)
	}
	window := s.homepageRate[tokenID]
	if window == nil || now.Sub(window.start) >= time.Minute {
		s.homepageRate[tokenID] = &homepageWindow{start: now, count: 1}
		return true
	}
	if window.count >= homepagePerMin {
		return false
	}
	window.count++
	return true
}

// homepageSummary returns the cached JSON, or rebuilds it. A failure in one
// optional section (for example a database without the school tables) marks the
// answer degraded without hiding the rest of the dashboard.
func (s *Server) homepageSummary(now time.Time) []byte {
	s.homepageMu.Lock()
	if len(s.homepageBody) > 0 && now.Sub(s.homepageAt) < homepageCacheFor {
		body := s.homepageBody
		s.homepageMu.Unlock()
		return body
	}
	s.homepageMu.Unlock()

	summary := homepageSummary{
		Status:    "ok",
		Version:   s.version,
		Mode:      "server",
		UpdatedAt: now.UnixMilli(),
	}
	if !s.startedAt.IsZero() {
		summary.UptimeSeconds = int64(now.Sub(s.startedAt).Seconds())
	}
	if s.stats != nil {
		if overview, err := s.stats.Overview(stats.Scope{Mode: "career"}); err == nil {
			summary.Flights = overview.Missions
			summary.Pilots = overview.Players
		} else {
			summary.Status = "degraded"
		}
	}
	if s.db != nil {
		rows, err := s.db.Query(
			`SELECT kind, COUNT(*) FROM school_items WHERE status = 'published' GROUP BY kind`)
		if err == nil {
			for rows.Next() {
				var kind string
				var count int
				if rows.Scan(&kind, &count) == nil {
					switch kind {
					case "lesson":
						summary.Lessons = count
					case "card":
						summary.Fiches = count
					case "quiz":
						summary.Quizzes = count
					}
				}
			}
			rows.Close()
		}
		var members int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE active = 1`).Scan(&members); err == nil {
			summary.Members = members
		} else {
			summary.Status = "degraded"
		}
		if list, err := s.db.MissionsWithData(db.SourceLive, 1); err == nil && len(list) > 0 {
			summary.LastFlight = list[0].Name
			summary.LastFlightAt = list[0].StartedAt
		}
	}
	if s.auth != nil {
		if board, err := s.auth.SchoolLeaderboard(1); err == nil && len(board) > 0 && board[0].Points > 0 {
			top := board[0]
			if top.DisplayName != "" {
				summary.TopPilot = top.DisplayName
			} else {
				summary.TopPilot = top.Username
			}
			summary.TopPoints = top.Points
		}
	}

	body, err := json.Marshal(summary)
	if err != nil {
		return []byte(`{"status":"degraded"}`)
	}
	s.homepageMu.Lock()
	s.homepageBody = body
	s.homepageAt = now
	s.homepageMu.Unlock()
	return body
}
