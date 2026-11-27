package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"dcsmanager/internal/checklist"
	"dcsmanager/internal/db"
)

func TestChecklistPrefsAPI(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "prefs-api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := &Server{db: database}

	created := checklist.Checklist{Name: "Before start", Phase: "prestart", Items: []checklist.Item{{Text: "Battery"}}}
	rec := httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodPost, "/api/checklists", strings.NewReader(checklistBody(t, created))))
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var saved checklist.Checklist
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}

	body := fmt.Sprintf(`{"prefs":[{"uid":%q,"favorite":true,"position":0}]}`, saved.UID)
	rec = httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodPut, "/api/checklists/prefs", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("put prefs: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodGet, "/api/checklists/prefs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get prefs: %d %s", rec.Code, rec.Body.String())
	}
	var prefs struct {
		Prefs []checklist.Pref `json:"prefs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &prefs); err != nil {
		t.Fatal(err)
	}
	if len(prefs.Prefs) != 1 || !prefs.Prefs[0].Favorite || prefs.Prefs[0].UID != saved.UID {
		t.Fatalf("prefs = %+v", prefs.Prefs)
	}

	// A malformed batch is rejected before touching the database.
	rec = httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodPut, "/api/checklists/prefs", strings.NewReader(`{"prefs":[{"uid":""}]}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty uid: %d %s", rec.Code, rec.Body.String())
	}
}

func TestChecklistRunsAPI(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "runs-api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := &Server{db: database}

	created := checklist.Checklist{Name: "Before start", Phase: "prestart", Items: []checklist.Item{{Text: "Battery"}}}
	rec := httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodPost, "/api/checklists", strings.NewReader(checklistBody(t, created))))
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var saved checklist.Checklist
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}

	runBody := `{"runUid":"run_api_1","checked":1,"total":1,"completed":true,"startedAt":1000,"finishedAt":2000,"aircraft":"F-16C_50"}`
	rec = httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodPost, "/api/checklists/"+saved.UID+"/runs", strings.NewReader(runBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("post run: %d %s", rec.Code, rec.Body.String())
	}
	var stored checklist.Run
	if err := json.Unmarshal(rec.Body.Bytes(), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.RunUID != "run_api_1" || stored.ChecklistUID != saved.UID || !stored.Completed {
		t.Fatalf("stored = %+v", stored)
	}

	// Replaying the request must not create a second run.
	rec = httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodPost, "/api/checklists/"+saved.UID+"/runs", strings.NewReader(runBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("replay: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodGet, "/api/checklists/"+saved.UID+"/runs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list runs: %d %s", rec.Code, rec.Body.String())
	}
	var runs struct {
		Runs []checklist.Run `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs.Runs) != 1 || runs.Runs[0].RunUID != "run_api_1" {
		t.Fatalf("runs = %+v", runs.Runs)
	}

	// The library response carries the latest runs for the card badges.
	rec = httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodGet, "/api/checklists", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var library struct {
		Latest []checklist.Run `json:"latestRuns"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &library); err != nil {
		t.Fatal(err)
	}
	if len(library.Latest) != 1 || library.Latest[0].ChecklistUID != saved.UID {
		t.Fatalf("latestRuns = %+v", library.Latest)
	}
}

func TestChecklistRunsAPIValidation(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "runs-errors.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := &Server{db: database}

	created := checklist.Checklist{Name: "Before start", Phase: "prestart", Items: []checklist.Item{{Text: "Battery"}}}
	rec := httptest.NewRecorder()
	s.handleChecklists(rec, httptest.NewRequest(http.MethodPost, "/api/checklists", strings.NewReader(checklistBody(t, created))))
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var saved checklist.Checklist
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		method string
		path   string
		body   string
		want   int
	}{
		{http.MethodGet, "/api/checklists/nope/runs", "", http.StatusNotFound},
		{http.MethodPost, "/api/checklists/" + saved.UID + "/runs", `{"checked":2,"total":1}`, http.StatusBadRequest},
		{http.MethodPost, "/api/checklists/" + saved.UID + "/runs", `not json`, http.StatusBadRequest},
		{http.MethodGet, "/api/checklists/" + saved.UID + "/runs?limit=nope", "", http.StatusBadRequest},
		{http.MethodDelete, "/api/checklists/" + saved.UID + "/runs", "", http.StatusMethodNotAllowed},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		s.handleChecklists(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != tc.want {
			t.Errorf("%s %s: %d, want %d (%s)", tc.method, tc.path, rec.Code, tc.want, rec.Body.String())
		}
	}
}
