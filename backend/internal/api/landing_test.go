package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dcsmanager/internal/db"
	"dcsmanager/internal/landing"
	"dcsmanager/internal/model"
)

func landingTestServer(t *testing.T) (*Server, *db.DB) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "landing.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	s := &Server{db: database, hub: newHub(), landingIngest: landing.NewListener(database)}
	return s, database
}

func landingPayload(uid, airfield string, sink float64) []byte {
	body, _ := json.Marshal(landing.Envelope{
		Type: "landing",
		Session: landing.SessionPayload{
			UID:       "session-test",
			Name:      "Landing Test",
			Theatre:   "Caucasus",
			Aircraft:  "FA-18C_hornet",
			Pilot:     "Cellar",
			Callsign:  "Colt 1-1",
			StartedAt: time.Now().UnixMilli(),
			Training:  true,
		},
		Landing: landing.LandingPayload{
			UID:      uid,
			Aircraft: "FA-18C_hornet",
			Pilot:    "Cellar",
			Callsign: "Colt 1-1",
			Airfield: airfield,
			SinkMps:  sink,
			RollDeg:  2,
			PitchDeg: 8,
			SpeedMps: 65,
			RealTS:   time.Now().UnixMilli(),
		},
	})
	return body
}

func TestLandingSimulateIsPurged(t *testing.T) {
	s, database := landingTestServer(t)
	rec := httptest.NewRecorder()
	s.handleLandingSimulate(rec, httptest.NewRequest(http.MethodPost, "/api/landing/simulate",
		strings.NewReader(`{"sinkMps":1.2,"rollDeg":2,"pitchDeg":8}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("simulate status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		OK      bool          `json:"ok"`
		Landing model.Landing `json:"landing"`
		Phrase  string        `json:"phrase"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.OK || body.Landing.Score != 96 || body.Landing.Grade != "excellent" {
		t.Fatalf("response = %+v", body)
	}
	if !strings.Contains(body.Phrase, "landing") {
		t.Fatalf("phrase = %q", body.Phrase)
	}
	items, err := database.Landings(db.LandingFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("simulated rows should be purged, got %d", len(items))
	}
}

func TestLandingOverviewAndRecent(t *testing.T) {
	s, _ := landingTestServer(t)
	for _, uid := range []string{"landing-a", "landing-b"} {
		if _, err := s.landingIngest.Ingest(landingPayload(uid, "Kutaisi", 1.2)); err != nil {
			t.Fatal(err)
		}
	}
	// A newer Batumi touchdown must not become the "latest" of a Kutaisi view.
	if _, err := s.landingIngest.Ingest(landingPayload("landing-c", "Batumi", 2.0)); err != nil {
		t.Fatal(err)
	}

	// limit only applies to the history page; the overview aggregates the period.
	rec := httptest.NewRecorder()
	s.handleLandingOverview(rec, httptest.NewRequest(http.MethodGet, "/api/landing/overview?limit=1&airfield=Kutaisi", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d: %s", rec.Code, rec.Body.String())
	}
	var overview struct {
		Enabled  bool             `json:"enabled"`
		Overview landing.Overview `json:"overview"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	if !overview.Enabled || overview.Overview.Landings != 2 || overview.Overview.AverageScore != 96 {
		t.Fatalf("overview = %+v", overview)
	}

	rec = httptest.NewRecorder()
	s.handleLandingRecent(rec, httptest.NewRequest(http.MethodGet, "/api/landing/recent?limit=1&airfield=Kutaisi", nil))
	var recent struct {
		Landings []model.Landing `json:"landings"`
		Latest   *model.Landing  `json:"latest"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &recent); err != nil {
		t.Fatal(err)
	}
	if len(recent.Landings) != 1 || recent.Latest == nil || recent.Latest.Airfield != "Kutaisi" {
		t.Fatalf("recent = %+v", recent)
	}
	if !recent.Latest.Training {
		t.Fatal("training flag missing from the API response")
	}
}
