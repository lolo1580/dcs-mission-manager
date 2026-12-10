package api

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dcsmanager/internal/aerodrome"
	"dcsmanager/internal/db"
)

func missionTestServer(t *testing.T) (*Server, *db.DB, string) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "missions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	catalog, err := aerodrome.Load()
	if err != nil {
		t.Fatal(err)
	}
	saved := t.TempDir()
	moose := filepath.Join(saved, "Moose.lua")
	if err := os.WriteFile(moose, []byte("MOOSE = {}\nRANGE = {}\nCOORDINATE = {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: database, hub: newHub(), aerodromes: catalog}
	s.cfg.SavedGames = saved
	s.cfg.MooseLua = moose
	return s, database, saved
}

func missionBody(name string) string {
	return `{"name":"` + name + `","theatre":"Caucasus","aircraft":"FA-18C_hornet","airfield":"Kutaisi","training":true,"targets":[{"name":"Target 1","lat":42.30,"lng":41.70,"goodHitM":50},{"name":"Target 2","lat":42.31,"lng":41.71}]}`
}

func TestMissionGenerateCreatesMizAndPlan(t *testing.T) {
	s, database, saved := missionTestServer(t)
	rec := httptest.NewRecorder()
	s.handleMissionGenerate(rec, httptest.NewRequest(http.MethodPost, "/api/missions/generate", strings.NewReader(missionBody("Training Test"))))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var response missionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.OK || response.Mission.Path == "" || response.Mission.Warning != "" {
		t.Fatalf("response = %+v", response)
	}
	if strings.Contains(response.Mission.Path, saved) || strings.Contains(response.Mission.Path, "Users") {
		t.Fatalf("mission path leaked the profile: %q", response.Mission.Path)
	}
	missionFile := filepath.Join(saved, "Missions", response.Mission.Name+".miz")
	zr, err := zip.OpenReader(missionFile)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	entries := map[string]*zip.File{}
	for _, f := range zr.File {
		entries[f.Name] = f
	}
	for _, name := range []string{"mission", "options", "warehouses", "theatre", "l10n/DEFAULT/dictionary", "l10n/DEFAULT/mapResource", "l10n/DEFAULT/dcsmanager-range.lua"} {
		if entries[name] == nil {
			t.Fatalf("missing %s in .miz", name)
		}
	}
	mission := readZipFile(t, entries["mission"])
	if strings.Contains(mission, "__DCSM_") {
		t.Fatal("mission still contains a placeholder")
	}
	if !strings.Contains(mission, `["skill"]="Client"`) || !strings.Contains(mission, `["theatre"]="Caucasus"`) {
		t.Fatal("mission does not contain the generated player/theatre")
	}
	dictionary := readZipFile(t, entries["l10n/DEFAULT/dictionary"])
	if !strings.Contains(dictionary, "DCSM_TRAINING = true") {
		t.Fatal("dictionary missing the training flag")
	}
	if strings.Contains(dictionary, "DCSM_RANGE_CONFIG") {
		t.Fatal("range script must not be embedded in the dictionary")
	}
	rangeScript := readZipFile(t, entries["l10n/DEFAULT/dcsmanager-range.lua"])
	for _, want := range []string{"DCSM_RANGE_CONFIG", "Target 1", "MOOSE = {}"} {
		if !strings.Contains(rangeScript, want) {
			t.Fatalf("range script missing %q", want)
		}
	}
	if response.Plan.ID == 0 || len(response.Plan.Route) != 3 {
		t.Fatalf("plan = %+v", response.Plan)
	}
	if strings.Contains(response.Plan.Notes, saved) || strings.Contains(response.Plan.Notes, "Users") {
		t.Fatalf("plan notes leaked the profile path: %q", response.Plan.Notes)
	}
	plans, err := database.FlightPlans(10)
	if err != nil || len(plans) != 1 {
		t.Fatalf("plans = %+v, %v", plans, err)
	}
	rec = httptest.NewRecorder()
	s.handleMissionPlans(rec, httptest.NewRequest(http.MethodGet, "/api/missions/plans", nil))
	var planList struct {
		Plans []map[string]any `json:"plans"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &planList); err != nil {
		t.Fatal(err)
	}
	if len(planList.Plans) != 1 {
		t.Fatalf("plan list = %+v", planList)
	}

	// A second generation must not overwrite the first file.
	rec = httptest.NewRecorder()
	s.handleMissionGenerate(rec, httptest.NewRequest(http.MethodPost, "/api/missions/generate", strings.NewReader(missionBody("Training Test"))))
	if rec.Code != http.StatusOK {
		t.Fatalf("second status = %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(saved, "Missions", response.Mission.Name+" (2).miz")); err != nil {
		t.Fatalf("second mission was not suffixed: %v", err)
	}
}

func TestMissionGenerateFreeFlightAndValidation(t *testing.T) {
	s, _, _ := missionTestServer(t)
	body := `{"name":"Free Flight","airfield":"Kutaisi","training":false}`
	rec := httptest.NewRecorder()
	s.handleMissionGenerate(rec, httptest.NewRequest(http.MethodPost, "/api/missions/generate", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var response missionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Plan.ID == 0 || len(response.Plan.Route) != 1 {
		t.Fatalf("free plan = %+v", response.Plan)
	}

	rec = httptest.NewRecorder()
	s.handleMissionGenerate(rec, httptest.NewRequest(http.MethodPost, "/api/missions/generate", strings.NewReader(`{"name":"No targets","airfield":"Kutaisi","training":true}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("no-target status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleMissionGenerate(rec, httptest.NewRequest(http.MethodPost, "/api/missions/generate", strings.NewReader(`{"name":"Bad field","airfield":"Nowhere","training":false}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("bad-airfield status = %d", rec.Code)
	}
}

func TestPublicPlanNotesHidesPathsAndDuplicates(t *testing.T) {
	got := publicPlanNotes("Mission file: C:\\Users\\someone\\Saved Games\\DCS\\Missions\\Test.miz\nWarning: one\nWarning: two\n")
	if strings.Contains(got, "someone") || strings.Contains(got, "Warning: two") {
		t.Fatalf("sanitized notes = %q", got)
	}
	if !strings.Contains(got, "Mission file: Test.miz") {
		t.Fatalf("basename missing: %q", got)
	}
}

func TestAbsoluteMissionPath(t *testing.T) {
	cases := map[string]bool{
		`C:\Users\someone\Saved Games\DCS\Missions\Test.miz`: true,
		`C:/Users/someone/Saved Games/DCS/Missions/Test.miz`: true,
		`\\server\share\Test.miz`:                            true,
		`/home/someone/Test.miz`:                             true,
		`Saved Games/DCS/Missions/Test.miz`:                  false,
		`Test.miz`:                                           false,
	}
	for path, want := range cases {
		if got := absoluteMissionPath(path); got != want {
			t.Errorf("absoluteMissionPath(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestMissionAirfields(t *testing.T) {
	s, _, _ := missionTestServer(t)
	rec := httptest.NewRecorder()
	s.handleMissionAirfields(rec, httptest.NewRequest(http.MethodGet, "/api/missions/airfields?theatre=Caucasus", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Theatres  []string              `json:"theatres"`
		Airfields []aerodrome.Aerodrome `json:"airfields"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Airfields) == 0 || len(body.Theatres) == 0 {
		t.Fatalf("body = %+v", body)
	}
}

func readZipFile(t *testing.T, f *zip.File) string {
	t.Helper()
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
