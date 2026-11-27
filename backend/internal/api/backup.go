package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dcsmanager/internal/backup"
	"dcsmanager/internal/config"
	"dcsmanager/internal/install"
)

// backupDir is where the manager keeps profile archives: beside the database,
// under backups/, so the manager's state stays in one folder. It mirrors the
// CLI's own location.
func (s *Server) backupDir() string {
	dir := filepath.Dir(s.cfg.DBPath)
	if dir == "" || dir == "." {
		return filepath.Join("data", "backups")
	}
	return filepath.Join(dir, "backups")
}

// handleBackupCategories lists the categories a backup can include.
//
//	GET /api/backup/categories
func (s *Server) handleBackupCategories(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"categories": backup.Categories,
		"default":    backup.DefaultCategories(),
		"savedGames": s.cfg.SavedGames,
		"directory":  s.backupDir(),
	})
}

// handleBackupSettings reads or writes the scheduled-backup settings.
//
//	GET /api/backup/settings
//	PUT /api/backup/settings   {auto, interval, hour, retention, categories, mappings}
func (s *Server) handleBackupSettings(w http.ResponseWriter, r *http.Request) {
	if s.Mode() == "server" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPut && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, PUT")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or PUT"})
		return
	}

	root, err := config.UserDataRoot()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	user, err := config.ReadUserSettings(root)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	if r.Method == http.MethodPut || r.Method == http.MethodPost {
		var incoming config.BackupSettings
		if err := decodeJSONBody(r, &incoming); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
			return
		}
		if incoming.Interval == "" {
			incoming.Interval = "daily"
		}
		if incoming.Interval != "daily" && incoming.Interval != "weekly" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "interval must be daily or weekly"})
			return
		}
		if incoming.Hour < 0 || incoming.Hour > 23 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "hour must be between 0 and 23"})
			return
		}
		if incoming.Retention == 0 {
			incoming.Retention = 5
		}
		if incoming.Retention < 1 || incoming.Retention > 50 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "retention must be between 1 and 50"})
			return
		}
		if len(incoming.Categories) == 0 {
			incoming.Categories = backup.DefaultCategories()
		}
		if _, err := backup.Resolve(incoming.Categories); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		// The client cannot forge the status line: only the scheduler updates it.
		incoming.LastRun = user.Backup.LastRun
		incoming.LastResult = user.Backup.LastResult
		user.Backup = incoming
		if err := config.WriteUserSettings(root, user); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}

	settings := user.Backup
	if settings.Interval == "" {
		settings.Interval = "daily"
	}
	if settings.Retention == 0 {
		settings.Retention = 5
	}
	if settings.Hour == 0 && settings.LastRun == 0 && len(settings.Categories) == 0 &&
		!settings.Auto && !settings.Mappings {
		// A brand-new settings file: show 03:00 rather than midnight. Once the
		// user saves a schedule (and therefore categories), their chosen hour is
		// preserved even when it is 00:00.
		settings.Hour = 3
	}
	if len(settings.Categories) == 0 {
		settings.Categories = backup.DefaultCategories()
	}
	var nextRun int64
	if settings.Auto {
		nextRun = backup.NextRun(settings.Interval, settings.Hour, settings.LastRun, time.Now()).UnixMilli()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":   settings,
		"directory":  s.backupDir(),
		"savedGames": s.cfg.SavedGames,
		"nextRun":    nextRun,
	})
}

// handleBackup is the list/create endpoint.
//
//	GET  /api/backup   the stored archives
//	POST /api/backup   create one ({categories: [...]})
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := backup.List(s.backupDir())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"backups":    list,
			"directory":  s.backupDir(),
			"savedGames": s.cfg.SavedGames,
		})
	case http.MethodPost:
		s.createBackup(w, r)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or POST"})
	}
}

type createBackupRequest struct {
	Categories []string `json:"categories"`
}

func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) {
	var req createBackupRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
		return
	}
	if s.cfg.SavedGames == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "DCS Saved Games folder not found; set DCSMANAGER_SAVED_GAMES",
		})
		return
	}

	a, err := backup.Create(s.cfg.SavedGames, s.backupDir(), req.Categories, "")
	if err != nil {
		// An unknown category is the caller's mistake, not a server fault.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"backup": a})
}

type restoreBackupRequest struct {
	Name   string `json:"name"`
	DryRun bool   `json:"dryRun"`
	// Aircraft narrows a mappings restore to the selected Config\Input folders.
	// Empty restores every folder in the archive.
	Aircraft []string `json:"aircraft,omitempty"`
}

// handleBackupRestore restores a stored archive back into Saved Games.
//
//	POST /api/backup/restore   {name, dryRun}
//
// The name comes from the client, so it is resolved under the backup directory
// and anything that escapes it is refused: a "../" must not let a caller restore
// an arbitrary file on the machine.
func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
		return
	}
	var req restoreBackupRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
		return
	}
	path, err := safeJoin(s.backupDir(), req.Name)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if s.cfg.SavedGames == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "DCS Saved Games folder not found; set DCSMANAGER_SAVED_GAMES",
		})
		return
	}
	if !req.DryRun {
		categories, err := backup.CategoriesOf(path)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if containsCategory(categories, "input") {
			running, err := s.dcsRunningNow()
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "impossible de vérifier si DCS est fermé"})
				return
			}
			if running {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "Ferme DCS avant de restaurer les mappings."})
				return
			}
		}
	}

	res, err := backup.Restore(path, s.cfg.SavedGames, req.DryRun)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}

// handleBackupMappings lists the control bindings and the mapping-only archives.
//
//	GET  /api/backup/mappings
//	POST /api/backup/mappings
func (s *Server) handleBackupMappings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		scan, err := backup.ScanInput(s.cfg.SavedGames)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		list, err := backup.List(s.backupDir())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		var archives []backup.Archive
		for _, a := range list {
			if backup.IsInputArchive(a.Categories) {
				archives = append(archives, a)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"mappings":  scan,
			"archives":  archives,
			"directory": s.backupDir(),
		})
	case http.MethodPost:
		if s.cfg.SavedGames == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "DCS Saved Games folder not found; set DCSMANAGER_SAVED_GAMES",
			})
			return
		}
		var req struct {
			Aircraft []string `json:"aircraft"`
		}
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
			return
		}
		scan, err := backup.ScanInput(s.cfg.SavedGames)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if scan.Files == 0 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "aucun mapping trouvé dans Config\\Input"})
			return
		}
		a, err := backup.CreateMappings(s.cfg.SavedGames, s.backupDir(), req.Aircraft, s.version)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"backup": a, "mappings": scan})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or POST"})
	}
}

// handleBackupMappingsRestore restores one mapping-only archive. DCS must be
// closed so the restored files are not overwritten when the game exits.
//
//	POST /api/backup/mappings/restore   {name, dryRun}
func (s *Server) handleBackupMappingsRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
		return
	}
	var req restoreBackupRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
		return
	}
	check := s.dcsRunning
	if check == nil {
		check = install.DCSRunning
	}
	if !req.DryRun {
		running, err := check()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "impossible de vérifier si DCS est fermé"})
			return
		}
		if running {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Ferme DCS avant de restaurer les mappings."})
			return
		}
	}
	list, err := backup.List(s.backupDir())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var selected *backup.Archive
	for i := range list {
		if list[i].Name == req.Name {
			selected = &list[i]
			break
		}
	}
	if selected == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "archive not found"})
		return
	}
	if !backup.IsInputArchive(selected.Categories) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cette archive n’est pas une sauvegarde de mappings"})
		return
	}
	if s.cfg.SavedGames == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "DCS Saved Games folder not found; set DCSMANAGER_SAVED_GAMES",
		})
		return
	}
	res, err := backup.RestoreWithOptions(selected.Path, s.cfg.SavedGames, backup.RestoreOptions{
		DryRun:   req.DryRun,
		Aircraft: req.Aircraft,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}

// handleBackupDownload streams one stored archive as a file.
//
//	GET /api/backup/download/{name}
func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET"})
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/api/backup/download/")
	path, err := safeJoin(s.backupDir(), name)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// Lstat, not Stat: a symlink planted in the backup directory must not be
	// followed and served.
	info, err := os.Lstat(path)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "archive not found"})
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(path)+`"`)
	http.ServeFile(w, r, path)
}

func containsCategory(categories []string, want string) bool {
	for _, category := range categories {
		if strings.EqualFold(category, want) {
			return true
		}
	}
	return false
}

func (s *Server) dcsRunningNow() (bool, error) {
	check := s.dcsRunning
	if check == nil {
		check = install.DCSRunning
	}
	return check()
}

// safeJoin resolves name under dir and refuses a result that escapes it.
func safeJoin(dir, name string) (string, error) {
	if name == "" {
		return "", errBackupName
	}
	clean := filepath.Clean(filepath.Join(dir, filepath.FromSlash(name)))
	base := filepath.Clean(dir)
	if clean == base || !strings.HasPrefix(clean, base+string(os.PathSeparator)) {
		return "", errBackupName
	}
	return clean, nil
}

// decodeJSONBody decodes a small JSON body, capping its size.
func decodeJSONBody(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(dst)
}

var errBackupName = errors.New("invalid archive name")
