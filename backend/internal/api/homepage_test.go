package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"dcsmanager/internal/auth"
)

func createHomepageToken(t *testing.T, s *Server, userID int64, plain string, expiresAt int64) {
	t.Helper()
	if _, err := s.auth.CreateAPIToken(userID, "Homepage", auth.HashToken(plain), auth.TokenKindHomepage, []string{auth.ScopeHomepageRead}, expiresAt); err != nil {
		t.Fatalf("create homepage token: %v", err)
	}
}

func homepageRequest(s *Server, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/homepage", nil)
	if token != "" {
		req.Header.Set("X-API-Key", token)
	}
	rec := httptest.NewRecorder()
	s.handleHomepage(rec, req)
	return rec
}

func TestHomepageSummaryAndCache(t *testing.T) {
	s, _, _, member, _ := openSchoolServer(t)
	plain := "hp_test_token"
	createHomepageToken(t, s, member.ID, plain, 0)

	rec := homepageRequest(s, plain)
	if rec.Code != http.StatusOK {
		t.Fatalf("homepage = %d (%s)", rec.Code, rec.Body.String())
	}
	var first homepageSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if first.Status != "ok" || first.Mode != "server" {
		t.Fatalf("summary = %#v", first)
	}
	if first.Members != 3 {
		t.Fatalf("members = %d, want 3", first.Members)
	}
	if first.UpdatedAt == 0 {
		t.Fatal("updatedAt is missing")
	}

	// The second call must be served from the 30-second cache.
	rec = homepageRequest(s, plain)
	var second homepageSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &second)
	if second.UpdatedAt != first.UpdatedAt {
		t.Fatalf("cache miss: %d != %d", second.UpdatedAt, first.UpdatedAt)
	}
}

func TestHomepageRequiresHomepageToken(t *testing.T) {
	s, _, _, member, _ := openSchoolServer(t)

	if rec := homepageRequest(s, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("without token = %d, want 401", rec.Code)
	}

	desktop := "dcs_desktop"
	if _, err := s.auth.CreateAPIToken(member.ID, "Desktop", auth.HashToken(desktop), auth.TokenKindDesktop, []string{auth.ScopeSync}, 0); err != nil {
		t.Fatal(err)
	}
	if rec := homepageRequest(s, desktop); rec.Code != http.StatusForbidden {
		t.Fatalf("desktop token on homepage = %d, want 403", rec.Code)
	}

	expired := "hp_expired"
	createHomepageToken(t, s, member.ID, expired, time.Now().Add(-time.Hour).UnixMilli())
	if rec := homepageRequest(s, expired); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired token = %d, want 401", rec.Code)
	}
}

func TestHomepageTokenCannotSync(t *testing.T) {
	s, _, _, member, _ := openSchoolServer(t)
	plain := "hp_sync"
	createHomepageToken(t, s, member.ID, plain, 0)

	req := httptest.NewRequest(http.MethodPost, "/api/sync/upload", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	rec := httptest.NewRecorder()
	if _, ok := s.tokenUser(rec, req); ok {
		t.Fatal("a homepage token must not authenticate desktop sync")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("sync with homepage token = %d, want 403", rec.Code)
	}
}

func TestHomepageIsServerOnly(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleHomepage(rec, httptest.NewRequest(http.MethodGet, "/api/homepage", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("desktop homepage = %d, want 404", rec.Code)
	}
}
