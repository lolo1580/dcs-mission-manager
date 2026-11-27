package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"dcsmanager/internal/config"
)

func TestBackupSettingsAPI(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DCSMANAGER_DATA_ROOT", root)
	s := &Server{cfg: config.Config{
		DBPath:     filepath.Join(root, "dcsmanager.db"),
		SavedGames: filepath.Join(root, "Saved Games"),
	}}

	rec := httptest.NewRecorder()
	s.handleBackupSettings(rec, httptest.NewRequest(http.MethodGet, "/api/backup/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Settings   config.BackupSettings `json:"settings"`
		Directory  string                `json:"directory"`
		SavedGames string                `json:"savedGames"`
		NextRun    int64                 `json:"nextRun"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Settings.Interval != "daily" || body.Settings.Retention != 5 || len(body.Settings.Categories) == 0 {
		t.Fatalf("defaults = %+v", body.Settings)
	}
	if body.Directory == "" || body.SavedGames == "" {
		t.Fatalf("paths = %q %q", body.Directory, body.SavedGames)
	}

	payload := `{"auto":true,"interval":"weekly","hour":4,"retention":3,"categories":["config"],"mappings":true}`
	rec = httptest.NewRecorder()
	s.handleBackupSettings(rec, httptest.NewRequest(http.MethodPut, "/api/backup/settings", strings.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	user, err := config.ReadUserSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !user.Backup.Auto || user.Backup.Interval != "weekly" || user.Backup.Hour != 4 ||
		user.Backup.Retention != 3 || !user.Backup.Mappings {
		t.Fatalf("stored = %+v", user.Backup)
	}

	rec = httptest.NewRecorder()
	s.handleBackupSettings(rec, httptest.NewRequest(http.MethodPut, "/api/backup/settings",
		strings.NewReader(`{"interval":"hourly"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid interval: %d %s", rec.Code, rec.Body.String())
	}
}

func TestBackupSettingsHiddenOnServer(t *testing.T) {
	s := &Server{mode: "server"}
	rec := httptest.NewRecorder()
	s.handleBackupSettings(rec, httptest.NewRequest(http.MethodGet, "/api/backup/settings", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("server mode: %d", rec.Code)
	}
}
