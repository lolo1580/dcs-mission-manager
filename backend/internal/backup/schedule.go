package backup

import (
	"os"
	"time"
)

// Due reports whether a scheduled backup should run now.
//
// daily: the most recent occurrence of hour has passed since the last run.
// weekly: seven days have elapsed since the last run, with the same catch-up
// behaviour as daily before the first run. A clock that jumped backwards only
// delays a backup, never duplicates one.
func Due(interval string, hour int, lastRun int64, now time.Time) bool {
	if hour < 0 || hour > 23 {
		hour = 3
	}
	if lastRun <= 0 {
		// A fresh schedule waits for today's hour instead of firing the moment
		// it is enabled at 02:00 for a 03:00 backup.
		today := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
		return !now.Before(today)
	}
	switch interval {
	case "weekly":
		return now.Sub(time.UnixMilli(lastRun)) >= 7*24*time.Hour
	default: // daily
		return lastRun < mostRecentDaily(hour, now).UnixMilli()
	}
}

// NextRun is the next time a backup is expected, for display in the settings.
func NextRun(interval string, hour int, lastRun int64, now time.Time) time.Time {
	if hour < 0 || hour > 23 {
		hour = 3
	}
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if !now.Before(next) {
		next = next.AddDate(0, 0, 1)
	}
	if interval == "weekly" && lastRun > 0 {
		weekly := time.UnixMilli(lastRun).AddDate(0, 0, 7)
		if weekly.After(next) {
			return weekly
		}
	}
	return next
}

func mostRecentDaily(hour int, now time.Time) time.Time {
	scheduled := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if now.Before(scheduled) {
		scheduled = scheduled.AddDate(0, 0, -1)
	}
	return scheduled
}

// PruneAuto deletes the oldest scheduled archives beyond retention. Manual
// archives, including the .prerestore.zip safety copies, are never touched.
func PruneAuto(dir string, retention int) (int, error) {
	if retention <= 0 {
		retention = 5
	}
	archives, err := List(dir)
	if err != nil {
		return 0, err
	}
	var auto []Archive
	for _, archive := range archives {
		if archive.Tag == "auto" {
			auto = append(auto, archive)
		}
	}
	removed := 0
	for i := retention; i < len(auto); i++ {
		if err := os.Remove(auto[i].Path); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
