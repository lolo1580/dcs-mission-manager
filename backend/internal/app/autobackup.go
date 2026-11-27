package app

import (
	"fmt"
	"log"
	"path/filepath"
	"time"

	"dcsmanager/internal/backup"
	"dcsmanager/internal/config"
)

// startAutoBackup runs the scheduled profile backup in desktop mode. It reads
// the schedule from settings.json (the same file the Settings page writes) and
// records the last result there, so the UI can show it without a second store.
func startAutoBackup(cfg config.Config, stop <-chan struct{}) {
	if cfg.Mode == "server" || cfg.SavedGames == "" {
		return
	}
	root, err := config.UserDataRoot()
	if err != nil {
		log.Printf("backup: settings folder: %v", err)
		return
	}
	dir := backupDir(cfg)
	var retryAfter time.Time

	run := func() {
		if time.Now().Before(retryAfter) {
			return
		}
		settings, err := config.ReadUserSettings(root)
		if err != nil {
			log.Printf("backup: read settings: %v", err)
			retryAfter = time.Now().Add(30 * time.Minute)
			return
		}
		schedule := settings.Backup
		if !schedule.Auto {
			return
		}
		if !backup.Due(schedule.Interval, schedule.Hour, schedule.LastRun, time.Now()) {
			return
		}

		categories := schedule.Categories
		if len(categories) == 0 {
			categories = backup.DefaultCategories()
		}
		archive, err := backup.CreateTagged(cfg.SavedGames, dir, categories, Version, "auto")
		if err != nil {
			log.Printf("backup: scheduled profile backup: %v", err)
			recordAutoResult(root, 0, "error: "+err.Error())
			// A locked logbook or a transient disk error should not wait a whole
			// day, but it should not retry every five minutes either.
			retryAfter = time.Now().Add(30 * time.Minute)
			return
		}

		detail := fmt.Sprintf("%s: %d file(s), %s", archive.Name, archive.Entries, humanBytes(archive.Bytes))
		if schedule.Mappings {
			mappings, mErr := backup.CreateMappingsTagged(cfg.SavedGames, dir, nil, Version, "auto")
			if mErr != nil {
				detail += "; mappings error: " + mErr.Error()
				log.Printf("backup: scheduled mappings backup: %v", mErr)
			} else {
				detail += fmt.Sprintf("; %s: %d file(s), %s",
					mappings.Name, mappings.Entries, humanBytes(mappings.Bytes))
			}
		}
		recordAutoResult(root, time.Now().UnixMilli(), detail)

		if removed, err := backup.PruneAuto(dir, schedule.Retention); err != nil {
			log.Printf("backup: retention: %v", err)
		} else if removed > 0 {
			log.Printf("backup: removed %d old scheduled archive(s)", removed)
		}
		log.Printf("backup: %s", detail)
	}

	go func() {
		// Run once at startup, but off the HTTP start path: a large category can
		// take minutes and must not delay the window or the API.
		run()
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}

// recordAutoResult writes the last scheduled-backup status. lastRun is 0 on a
// failure, so the next tick retries without pretending the backup happened.
func recordAutoResult(root string, lastRun int64, result string) {
	settings, err := config.ReadUserSettings(root)
	if err != nil {
		log.Printf("backup: record result: %v", err)
		return
	}
	if lastRun > 0 {
		settings.Backup.LastRun = lastRun
	}
	settings.Backup.LastResult = result
	if err := config.WriteUserSettings(root, settings); err != nil {
		log.Printf("backup: record result: %v", err)
	}
}

func backupDir(cfg config.Config) string {
	dir := filepath.Dir(cfg.DBPath)
	if dir == "" || dir == "." {
		return filepath.Join("data", "backups")
	}
	return filepath.Join(dir, "backups")
}

func humanBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
