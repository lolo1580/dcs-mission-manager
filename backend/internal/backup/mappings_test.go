package backup

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanInput(t *testing.T) {
	sg := t.TempDir()
	put := func(rel, body string) {
		t.Helper()
		path := filepath.Join(sg, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("Config/Input/disabled.lua", "return")
	put("Config/Input/F-16C_50/keyboard/Keyboard.diff.lua", "kb")
	put("Config/Input/F-16C_50/joystick/Stick.diff.lua", "stick")
	put("Config/Input/FA-18C_hornet/keyboard/Keyboard.diff.lua", "kb")

	scan, err := ScanInput(sg)
	if err != nil {
		t.Fatal(err)
	}
	if scan.Files != 4 || scan.Bytes != int64(len("return")+len("kb")+len("stick")+len("kb")) {
		t.Fatalf("scan = %+v", scan)
	}
	if len(scan.Aircraft) != 2 {
		t.Fatalf("aircraft = %+v", scan.Aircraft)
	}
	if scan.Aircraft[0].Name != "F-16C_50" || scan.Aircraft[0].Files != 2 {
		t.Fatalf("first aircraft = %+v", scan.Aircraft[0])
	}
	if len(scan.Aircraft[0].Devices) != 2 {
		t.Fatalf("devices = %v", scan.Aircraft[0].Devices)
	}
}

func TestScanInputMissing(t *testing.T) {
	scan, err := ScanInput(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Aircraft) != 0 || scan.Files != 0 {
		t.Fatalf("scan = %+v", scan)
	}
}

func TestIsInputArchive(t *testing.T) {
	if !IsInputArchive([]string{"input"}) || !IsInputArchive([]string{"INPUT"}) {
		t.Fatal("input archive not recognized")
	}
	if IsInputArchive([]string{"input", "config"}) || IsInputArchive(nil) {
		t.Fatal("non-input archive accepted")
	}
}

func TestCreateMappingsSelection(t *testing.T) {
	sg := t.TempDir()
	out := t.TempDir()
	put := func(rel, body string) {
		t.Helper()
		path := filepath.Join(sg, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("Config/Input/disabled.lua", "root")
	put("Config/Input/F-16C_50/keyboard/Keyboard.diff.lua", "viper")
	put("Config/Input/FA-18C_hornet/keyboard/Keyboard.diff.lua", "hornet")

	a, err := CreateMappings(sg, out, []string{"F-16C_50"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Aircraft) != 1 || a.Aircraft[0] != "F-16C_50" {
		t.Fatalf("archive aircraft = %v", a.Aircraft)
	}
	zr, err := zip.OpenReader(a.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	joined := strings.Join(names, "\n")
	if !strings.Contains(joined, "Config/Input/F-16C_50/keyboard/Keyboard.diff.lua") {
		t.Fatalf("selected file missing: %s", joined)
	}
	if strings.Contains(joined, "FA-18C_hornet") || strings.Contains(joined, "disabled.lua") {
		t.Fatalf("unselected entry present: %s", joined)
	}

	full, err := CreateMappings(sg, out, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	// A full archive has no aircraft filter in its manifest, but the archive
	// metadata now derives the folders from the entries so the UI can offer a
	// filtered restore.
	if len(full.Aircraft) != 2 || full.Aircraft[0] != "F-16C_50" || full.Aircraft[1] != "FA-18C_hornet" {
		t.Fatalf("full archive aircraft = %v", full.Aircraft)
	}
	if _, err := CreateMappings(sg, out, []string{"../escape"}, "test"); err == nil {
		t.Fatal("invalid aircraft accepted")
	}
}

func TestRestoreMappingsFilterByAircraft(t *testing.T) {
	sg := t.TempDir()
	out := t.TempDir()
	put := func(rel, body string) string {
		t.Helper()
		path := filepath.Join(sg, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	root := put("Config/Input/disabled.lua", "root-old")
	viper := put("Config/Input/F-16C_50/keyboard/Keyboard.diff.lua", "viper-old")
	hornet := put("Config/Input/FA-18C_hornet/keyboard/Keyboard.diff.lua", "hornet-old")

	full, err := CreateMappings(sg, out, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, viper, hornet} {
		if err := os.WriteFile(path, []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	res, err := RestoreWithOptions(full.Path, sg, RestoreOptions{Aircraft: []string{"f-16c_50"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 1 {
		t.Fatalf("restored %d files, want 1", res.Files)
	}
	if data, _ := os.ReadFile(viper); string(data) != "viper-old" {
		t.Fatalf("viper = %q, want the archived value", data)
	}
	if data, _ := os.ReadFile(hornet); string(data) != "new" {
		t.Fatalf("hornet = %q, should not be restored", data)
	}
	if data, _ := os.ReadFile(root); string(data) != "new" {
		t.Fatalf("disabled.lua = %q, root files must be excluded by a filtered restore", data)
	}

	if _, err := RestoreWithOptions(full.Path, sg, RestoreOptions{Aircraft: []string{"MiG-29"}}); err == nil {
		t.Fatal("an aircraft absent from the archive should be reported")
	}
}

func TestRestoreMappingsKeepsUnselectedAircraft(t *testing.T) {
	sg := t.TempDir()
	out := t.TempDir()
	viper := filepath.Join(sg, "Config", "Input", "F-16C_50", "keyboard", "Keyboard.diff.lua")
	hornet := filepath.Join(sg, "Config", "Input", "FA-18C_hornet", "keyboard", "Keyboard.diff.lua")
	for _, path := range []string{viper, hornet} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(viper, []byte("viper-old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hornet, []byte("hornet-old"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, err := CreateMappings(sg, out, []string{"F-16C_50"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(viper, []byte("viper-new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hornet, []byte("hornet-new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(a.Path, sg, false); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(viper); string(data) != "viper-old" {
		t.Fatalf("viper = %q", data)
	}
	if data, _ := os.ReadFile(hornet); string(data) != "hornet-new" {
		t.Fatalf("unselected hornet was overwritten: %q", data)
	}
}
