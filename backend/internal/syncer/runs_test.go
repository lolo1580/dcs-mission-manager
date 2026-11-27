package syncer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"dcsmanager/internal/checklist"
	"dcsmanager/internal/db"
)

func TestSyncDocumentsPullsAndPushesRuns(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "sync-runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	now := time.Now().UnixMilli()
	localChecklist, err := database.SaveChecklist(checklist.Checklist{
		Name: "Local", Phase: "prestart",
		Items: []checklist.Item{{Text: "Battery"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveChecklistPrefs(0, []checklist.Pref{
		{UID: localChecklist.UID, Favorite: true, Position: 0},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveChecklistRunFor(0, true, "", checklist.Run{
		RunUID: "run_local_1", ChecklistUID: localChecklist.UID,
		Checked: 1, Total: 1, Completed: true,
		StartedAt: now - 1000, FinishedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	serverChecklist := checklist.Checklist{
		UID: "cl_server_1", Name: "From server", Phase: "start", Visibility: "squadron",
		Revision: 1, Source: "user", CreatedAt: now - 2000, UpdatedAt: now - 1000,
		Items: []checklist.Item{{UID: "item_server", Text: "Fuel"}},
	}
	serverRun := checklist.Run{
		RunUID: "run_server_1", ChecklistUID: serverChecklist.UID,
		Checked: 1, Total: 1, Completed: true,
		StartedAt: now - 500, FinishedAt: now,
	}
	serverPref := checklist.Pref{
		UID: serverChecklist.UID, Favorite: true, Position: 1, UpdatedAt: now,
	}

	var (
		mu          sync.Mutex
		pushedPrefs []checklist.Pref
		pushedRuns  []checklist.Run
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/sync/pull":
			if got := r.URL.Query().Get("since"); got != "0" {
				t.Errorf("pull since = %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"checklists": []checklist.Checklist{serverChecklist},
				"prefs":      []checklist.Pref{serverPref},
				"runs":       []checklist.Run{serverRun},
				"cursor":     5,
			})
		case "/api/sync/push":
			var body struct {
				ClientID   string                `json:"clientId"`
				Checklists []checklist.Checklist `json:"checklists"`
				Prefs      []checklist.Pref      `json:"prefs"`
				Runs       []checklist.Run       `json:"runs"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("push decode: %v", err)
			}
			if body.ClientID != "desk_test" {
				t.Errorf("client id = %q", body.ClientID)
			}
			mu.Lock()
			pushedPrefs = append([]checklist.Pref(nil), body.Prefs...)
			pushedRuns = append([]checklist.Run(nil), body.Runs...)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"checklists": body.Checklists,
				"prefs":      body.Prefs,
				"runs":       body.Runs,
				"conflicts":  0,
				"cursor":     6,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := &Client{
		BaseURL: server.URL, Token: "token", ClientID: "desk_test",
		HTTP: server.Client(),
	}
	result, cursor, err := client.SyncDocuments(context.Background(), database, 0)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotPushed := append([]checklist.Run(nil), pushedRuns...)
	gotPrefs := append([]checklist.Pref(nil), pushedPrefs...)
	mu.Unlock()
	if len(gotPushed) != 1 || gotPushed[0].RunUID != "run_local_1" {
		t.Fatalf("pushed runs = %+v", gotPushed)
	}
	if len(gotPrefs) != 1 || gotPrefs[0].UID != localChecklist.UID || !gotPrefs[0].Favorite {
		t.Fatalf("pushed prefs = %+v", gotPrefs)
	}
	if result.Prefs != 1 || result.Runs != 1 || result.Checklists != 1 || cursor != 6 {
		t.Fatalf("result = %+v cursor=%d", result, cursor)
	}

	pulled, err := database.Checklist("cl_server_1")
	if err != nil || pulled.Name != "From server" {
		t.Fatalf("pulled checklist = %+v, %v", pulled, err)
	}
	runs, err := database.ChecklistRunsFor("cl_server_1", 10)
	if err != nil || len(runs) != 1 || runs[0].RunUID != "run_server_1" {
		t.Fatalf("pulled runs = %+v, %v", runs, err)
	}
	pendingPrefs, err := database.ExportChecklistPrefsForSync(10)
	if err != nil || len(pendingPrefs) != 0 {
		t.Fatalf("local pref not marked synced: %+v, %v", pendingPrefs, err)
	}
	prefs, err := database.ChecklistPrefs(0)
	if err != nil || len(prefs) != 2 {
		t.Fatalf("desktop prefs = %+v, %v", prefs, err)
	}
	pendingRuns, err := database.ExportChecklistRunsForSync(10)
	if err != nil || len(pendingRuns) != 0 {
		t.Fatalf("local run not marked synced: %+v, %v", pendingRuns, err)
	}
	pendingChecklists, err := database.ExportChecklistsForSync(10)
	if err != nil || len(pendingChecklists) != 0 {
		t.Fatalf("local checklist not marked synced: %+v, %v", pendingChecklists, err)
	}
}
