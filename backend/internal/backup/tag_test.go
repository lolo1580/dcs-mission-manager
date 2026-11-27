package backup

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateTaggedArchive(t *testing.T) {
	sg := t.TempDir()
	out := t.TempDir()
	path := filepath.Join(sg, "Config", "options.lua")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("options = {}"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, err := CreateTagged(sg, out, []string{"config"}, "test", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if a.Tag != "auto" {
		t.Fatalf("tag = %q", a.Tag)
	}
	if !strings.HasPrefix(a.Name, "dcsmanager-auto-") {
		t.Fatalf("name = %q", a.Name)
	}
	assertManifestTag(t, a.Path, "auto")
}

func TestCreateMappingsTaggedArchive(t *testing.T) {
	sg := t.TempDir()
	out := t.TempDir()
	path := filepath.Join(sg, "Config", "Input", "F-16C_50", "keyboard", "Keyboard.diff.lua")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("viper"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, err := CreateMappingsTagged(sg, out, nil, "test", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if a.Tag != "auto" {
		t.Fatalf("tag = %q", a.Tag)
	}
	if !strings.HasPrefix(a.Name, "dcsmanager-mappings-auto-") {
		t.Fatalf("name = %q", a.Name)
	}
	if len(a.Aircraft) != 1 || a.Aircraft[0] != "F-16C_50" {
		t.Fatalf("derived aircraft = %v", a.Aircraft)
	}
	assertManifestTag(t, a.Path, "auto")
}

func assertManifestTag(t *testing.T, path, want string) {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != manifestName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		var man Manifest
		if err := json.NewDecoder(rc).Decode(&man); err != nil {
			t.Fatal(err)
		}
		if man.Tag != want {
			t.Fatalf("manifest tag = %q, want %q", man.Tag, want)
		}
		return
	}
	t.Fatal("manifest missing")
}
