package backup

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDueDaily(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local)
	cases := []struct {
		name    string
		now     time.Time
		lastRun int64
		want    bool
	}{
		{"before the hour", day.Add(2 * time.Hour), 0, false},
		{"at the hour", day.Add(3 * time.Hour), 0, true},
		{"after the hour", day.Add(10 * time.Hour), 0, true},
		{"already ran today", day.Add(10 * time.Hour), day.Add(4 * time.Hour).UnixMilli(), false},
		{"ran yesterday", day.Add(10 * time.Hour), day.AddDate(0, 0, -1).Add(4 * time.Hour).UnixMilli(), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Due("daily", 3, tc.lastRun, tc.now); got != tc.want {
				t.Fatalf("Due = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDueWeekly(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.Local)
	if Due("weekly", 3, now.Add(-6*24*time.Hour).UnixMilli(), now) {
		t.Fatal("six days is too early")
	}
	if !Due("weekly", 3, now.Add(-7*24*time.Hour-time.Hour).UnixMilli(), now) {
		t.Fatal("seven days should be due")
	}
	if !Due("weekly", 3, 0, now) {
		t.Fatal("a first weekly backup should catch up after the hour")
	}
}

func TestNextRun(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local)
	if got := NextRun("daily", 3, 0, day.Add(2*time.Hour)); !got.Equal(day.Add(3 * time.Hour)) {
		t.Fatalf("next = %s", got)
	}
	if got := NextRun("daily", 3, 0, day.Add(4*time.Hour)); !got.Equal(day.AddDate(0, 0, 1).Add(3 * time.Hour)) {
		t.Fatalf("next = %s", got)
	}
}

func writeTestArchive(t *testing.T, dir, name, tag string, created time.Time) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create(manifestName)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(w).Encode(Manifest{
		Version:    1,
		CreatedAt:  created,
		Tag:        tag,
		Categories: []string{"config"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPruneAutoKeepsManualArchives(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeTestArchive(t, dir, "dcsmanager-auto-old.zip", "auto", now.Add(-3*time.Hour))
	writeTestArchive(t, dir, "dcsmanager-auto-mid.zip", "auto", now.Add(-2*time.Hour))
	writeTestArchive(t, dir, "dcsmanager-auto-new.zip", "auto", now.Add(-time.Hour))
	writeTestArchive(t, dir, "dcsmanager-backup-manual.zip", "", now)

	removed, err := PruneAuto(dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	for _, name := range []string{"dcsmanager-auto-mid.zip", "dcsmanager-auto-new.zip", "dcsmanager-backup-manual.zip"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s should remain: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "dcsmanager-auto-old.zip")); !os.IsNotExist(err) {
		t.Errorf("the oldest auto archive should be removed, got %v", err)
	}
}

func TestPruneAutoDefaultRetention(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		writeTestArchive(t, dir, "auto-"+string(rune('a'+i))+".zip", "auto", time.Now().Add(-time.Duration(i)*time.Hour))
	}
	if removed, err := PruneAuto(dir, 0); err != nil || removed != 0 {
		t.Fatalf("default retention should keep five archives: removed=%d err=%v", removed, err)
	}
}
