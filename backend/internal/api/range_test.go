package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"dcsmanager/internal/db"
	"dcsmanager/internal/training"
)

func rangeTestServer(t *testing.T) (*Server, *db.DB) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "range.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	s := &Server{db: database, hub: newHub(), rangeIngest: training.NewListener(database)}
	return s, database
}

func payload(t *testing.T, distance float64) []byte {
	t.Helper()
	body, err := json.Marshal(training.Envelope{
		Type: "range_pass",
		Session: training.SessionPayload{
			UID:       "range-test",
			Name:      "Weapon Practice",
			Theatre:   "Caucasus",
			Aircraft:  "FA-18C_hornet",
			Pilot:     "Cellar",
			StartedAt: 1_790_000_000_000,
		},
		Pass: training.PassPayload{
			Seq:          1,
			WeaponKind:   "bomb",
			WeaponName:   "Mk 118",
			Pilot:        "Cellar",
			Callsign:     "Colt 1-1",
			TargetName:   "Target 1",
			DistanceM:    distance,
			BearingDeg:   90,
			HeadingDeg:   0,
			AltReleaseM:  1000,
			IASReleaseMs: 150,
			Quality:      "good",
			RealTS:       1_790_000_100_000,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestRangeIngestAndReadEndpoints(t *testing.T) {
	s, _ := rangeTestServer(t)

	rec := httptest.NewRecorder()
	s.handleRangeIngest(rec, httptest.NewRequest(http.MethodPost, "/api/range/ingest", strings.NewReader(string(payload(t, 42)))))
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest status = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleRangeOverview(rec, httptest.NewRequest(http.MethodGet, "/api/range/overview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d", rec.Code)
	}
	var overview struct {
		Enabled  bool              `json:"enabled"`
		Overview training.Overview `json:"overview"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	if !overview.Enabled || overview.Overview.Passes != 1 || overview.Overview.CEPM != 42 {
		t.Fatalf("overview = %+v", overview)
	}

	rec = httptest.NewRecorder()
	s.handleRangePasses(rec, httptest.NewRequest(http.MethodGet, "/api/range/passes?weapon=bomb&pilot=Cellar", nil))
	var passes struct {
		Passes []map[string]any `json:"passes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &passes); err != nil {
		t.Fatal(err)
	}
	if len(passes.Passes) != 1 {
		t.Fatalf("passes = %d", len(passes.Passes))
	}

	rec = httptest.NewRecorder()
	s.handleRangeSession(rec, httptest.NewRequest(http.MethodGet, "/api/range/sessions/range-test", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("session status = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleRangeDebrief(rec, httptest.NewRequest(http.MethodGet, "/api/range/debrief?lang=fr", nil))
	var debrief struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &debrief); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(debrief.Text, "CEP") {
		t.Fatalf("debrief = %q", debrief.Text)
	}
}

func TestRangeSimulateDirectFallback(t *testing.T) {
	s, _ := rangeTestServer(t)
	// No UDP address: the endpoint reports the transport error and uses the
	// direct ingestion path, which still tests validation and persistence.
	rec := httptest.NewRecorder()
	s.handleRangeSimulate(rec, httptest.NewRequest(http.MethodPost, "/api/range/simulate",
		strings.NewReader(`{"kind":"gun","bypassSrs":true}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("simulate status = %d: %s", rec.Code, rec.Body.String())
	}
	var body simulateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.OK || body.Pass.ID == 0 || body.Pass.WeaponKind != "gun" {
		t.Fatalf("response = %+v", body)
	}
	if len(body.Stages) < 2 {
		t.Fatalf("stages = %+v", body.Stages)
	}
	for _, stage := range body.Stages {
		if stage.Name == "db" && !stage.OK {
			t.Fatalf("db stage = %+v", stage)
		}
	}
}

func TestRangeLastSessionAndAIUsage(t *testing.T) {
	s, database := rangeTestServer(t)
	rec := httptest.NewRecorder()
	s.handleRangeIngest(rec, httptest.NewRequest(http.MethodPost, "/api/range/ingest", strings.NewReader(string(payload(t, 42)))))
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest status = %d: %s", rec.Code, rec.Body.String())
	}
	session, err := database.RangeSessionByUID("range-test")
	if err != nil {
		t.Fatal(err)
	}
	passes, err := database.RangePassesForSession(session.ID, 10)
	if err != nil || len(passes) != 1 {
		t.Fatalf("passes = %+v, %v", passes, err)
	}
	if err := database.SaveRangeAICall(passes[0].ID, "nemotron-mini:4b", 30, 6, 200, true, ""); err != nil {
		t.Fatal(err)
	}

	rec = httptest.NewRecorder()
	s.handleRangeLastSession(rec, httptest.NewRequest(http.MethodGet, "/api/range/last-session?lang=fr", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("last session status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Session struct {
			UID string `json:"uid"`
		} `json:"session"`
		Text    string `json:"text"`
		AIUsage struct {
			Calls int64 `json:"calls"`
		} `json:"aiUsage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Session.UID != "range-test" || body.Text == "" || body.AIUsage.Calls != 1 {
		t.Fatalf("last session = %+v", body)
	}

	rec = httptest.NewRecorder()
	s.handleRangeAIUsage(rec, httptest.NewRequest(http.MethodGet, "/api/range/ai/usage?days=30", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"calls":1`) {
		t.Fatalf("usage status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestRangeEndpointsDegradeWithoutDatabase(t *testing.T) {
	s := &Server{hub: newHub()}
	for _, handler := range []http.HandlerFunc{
		s.handleRangeOverview,
		s.handleRangePasses,
		s.handleRangeSessions,
		s.handleRangeBias,
		s.handleRangeDebrief,
		s.handleRangeCEP,
	} {
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/api/range/overview", nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":false`) {
			t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	s.handleRangeIngest(rec, httptest.NewRequest(http.MethodPost, "/api/range/ingest", strings.NewReader("{}")))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("ingest without listener = %d", rec.Code)
	}
}
