package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"dcsmanager/internal/config"
	"dcsmanager/internal/db"
	"dcsmanager/internal/model"
)

func TestMissionTrackAPI(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "track-api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	missionID, err := database.StartMission("Replay", "Caucasus", "test")
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	for i := 1; i <= 8; i++ {
		samples = append(samples, model.Sample{
			UnitID: "u1", Name: "Viper", Type: "F-16C_50", Coalition: "blue",
			Lat: float64(i), Lng: float64(i), RealTS: int64(i) * 1000,
		})
	}
	if err := database.SaveSamples(missionID, samples); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: database, cfg: config.Config{TrackRetention: 24 * time.Hour}}

	rec := httptest.NewRecorder()
	s.handleMissionTrack(rec, httptest.NewRequest(http.MethodGet,
		fmt.Sprintf("/api/missions/%d/track?limit=4", missionID), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("track: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Enabled        bool              `json:"enabled"`
		RetentionHours int               `json:"retentionHours"`
		Mission        model.Mission     `json:"mission"`
		Units          []model.TrackUnit `json:"units"`
		Truncated      bool              `json:"truncated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Enabled || body.RetentionHours != 24 || body.Mission.ID != missionID {
		t.Fatalf("body = %+v", body)
	}
	// limit below 100 is clamped, so a short track is returned whole.
	if len(body.Units) != 1 || len(body.Units[0].Points) != 8 || body.Truncated {
		t.Fatalf("units = %+v truncated=%v", body.Units, body.Truncated)
	}
	if body.Units[0].Points[0].TS != 1000 || body.Units[0].Points[7].TS != 8000 {
		t.Fatalf("points = %+v", body.Units[0].Points)
	}
}

func TestMissionTrackAPIUnitFilter(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "track-filter.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	missionID, _ := database.StartMission("Filter", "Caucasus", "test")
	if err := database.SaveSamples(missionID, []model.Sample{
		{UnitID: "u1", Type: "F-16C_50", RealTS: 1000, Lat: 1, Lng: 1},
		{UnitID: "u2", Type: "Su-27", RealTS: 1000, Lat: 2, Lng: 2},
	}); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: database}
	rec := httptest.NewRecorder()
	s.handleMissionTrack(rec, httptest.NewRequest(http.MethodGet,
		fmt.Sprintf("/api/missions/%d/track?units=u2", missionID), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("track: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Units []model.TrackUnit `json:"units"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Units) != 1 || body.Units[0].UnitID != "u2" {
		t.Fatalf("units = %+v", body.Units)
	}
}

func TestMissionTrackAPIErrors(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "track-errors.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := &Server{db: database}

	cases := []struct {
		path string
		want int
	}{
		{"/api/missions/x/track", http.StatusBadRequest},
		{"/api/missions/0/track", http.StatusBadRequest},
		{"/api/missions/42/track", http.StatusNotFound},
		{"/api/missions/42/other", http.StatusNotFound},
		{"/api/missions/42/track?limit=nope", http.StatusBadRequest},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		s.handleMissionTrack(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("%s: %d, want %d (%s)", tc.path, rec.Code, tc.want, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	s.handleMissionTrack(rec, httptest.NewRequest(http.MethodPost, "/api/missions/1/track", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d, want 405", rec.Code)
	}
}

func TestMissionTrackAPIDisabledWithoutDatabase(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleMissionTrack(rec, httptest.NewRequest(http.MethodGet, "/api/missions/1/track", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Enabled {
		t.Fatal("enabled should be false without a database")
	}
}
