package missiongen

import (
	"archive/zip"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dcsmanager/internal/lua"
)

func TestProjectionMatchesKnownMissionCoordinates(t *testing.T) {
	// Batumi airport from pydcs: position (x=-355810.7, y=617386.2) and
	// geographic (41.6095968, 41.6002369). Our embedded dataset rounds the
	// coordinates, so allow a few hundred metres.
	x, y, err := ToMission("Caucasus", 41.610278, 41.599722)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(x-(-355810.7)) > 300 || math.Abs(y-617386.2) > 300 {
		t.Fatalf("Batumi projection = (%.1f, %.1f)", x, y)
	}
	if _, _, err := ToMission("Unknown", 0, 0); err == nil {
		t.Fatal("unsupported theatre should fail")
	}
}

func TestGenerateWritesValidMission(t *testing.T) {
	dir := t.TempDir()
	moose := filepath.Join(dir, "Moose.lua")
	if err := os.WriteFile(moose, []byte("MOOSE = {}\nRANGE = {}\nCOORDINATE = {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mooseRaw, _ := os.ReadFile(moose)
	result, err := Generate(Params{
		Name:       "Training Test",
		Theatre:    "Caucasus",
		Aircraft:   "FA-18C_hornet",
		Airfield:   "Kutaisi",
		StartLat:   42.176944,
		StartLng:   42.484722,
		AltitudeM:  2500,
		SpeedMps:   180,
		Targets:    []Target{{Name: "Target 1", Lat: 42.30, Lng: 41.70, GoodHitM: 50}},
		CenterLat:  42.30,
		CenterLng:  41.70,
		RadiusM:    5000,
		RangeName:  "Test Range",
		Training:   true,
		MooseLua:   string(mooseRaw),
		MissionDir: filepath.Join(dir, "Missions"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Warning != "" || result.Size == 0 {
		t.Fatalf("result = %+v", result)
	}
	zr, err := zip.OpenReader(result.LocalPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	files := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(data)
	}
	if strings.Contains(files["mission"], "__DCSM_") {
		t.Fatal("mission still contains a placeholder")
	}
	if _, err := lua.Parse([]byte(files["mission"])); err != nil {
		t.Fatalf("generated mission is not valid Lua: %v", err)
	}
	if !strings.Contains(files["mission"], "BRU33_2X_MK-82") {
		t.Fatal("mission does not carry the air-to-ground payload")
	}
	for _, want := range []string{`["static"]`, `["shape_name"]="sklad"`, "Target 1 container", "Target 1 barrels"} {
		if !strings.Contains(files["mission"], want) {
			t.Fatalf("mission is missing static target %q", want)
		}
	}
	if _, err := lua.Parse([]byte(files["l10n/DEFAULT/dictionary"])); err != nil {
		t.Fatalf("generated dictionary is not valid Lua: %v", err)
	}
	if _, err := lua.Parse([]byte(files["l10n/DEFAULT/mapResource"])); err != nil {
		t.Fatalf("generated mapResource is not valid Lua: %v", err)
	}
	if !strings.Contains(files["mission"], "a_do_script_file(getValueResourceByKey") || !strings.Contains(files["mission"], "ResKey_1") {
		t.Fatal("mission does not load the range script as a file")
	}
	if !strings.Contains(files["l10n/DEFAULT/mapResource"], `["ResKey_1"]="dcsmanager-range.lua"`) {
		t.Fatal("mapResource does not map ResKey_1")
	}
	for _, want := range []string{"DCSM_RANGE_CONFIG", "Target 1", "MOOSE = {}"} {
		if !strings.Contains(files["l10n/DEFAULT/dcsmanager-range.lua"], want) {
			t.Fatalf("range script missing %q", want)
		}
	}
	if strings.Contains(files["l10n/DEFAULT/dictionary"], "DCSM_RANGE_CONFIG") {
		t.Fatal("range script must not be embedded in the dictionary")
	}
	if files["theatre"] != "Caucasus" {
		t.Fatalf("theatre = %q", files["theatre"])
	}
}

func TestGeneratePlacesTargetsWithoutMoose(t *testing.T) {
	dir := t.TempDir()
	result, err := Generate(Params{
		Name:     "No Moose Training",
		Theatre:  "Caucasus",
		Airfield: "Kutaisi",
		StartLat: 42.176944,
		StartLng: 42.484722,
		Targets: []Target{
			{Name: "Alpha", Lat: 42.30, Lng: 41.70},
			{Name: "Bravo", Lat: 42.31, Lng: 41.71},
		},
		CenterLat:  42.30,
		CenterLng:  41.70,
		RadiusM:    5000,
		Training:   true,
		MissionDir: filepath.Join(dir, "Missions"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Warning == "" {
		t.Fatal("missing MOOSE should warn about inactive scoring")
	}
	zr, err := zip.OpenReader(result.LocalPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var mission string
	for _, f := range zr.File {
		if f.Name != "mission" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		mission = string(data)
	}
	if _, err := lua.Parse([]byte(mission)); err != nil {
		t.Fatalf("mission without MOOSE is not valid Lua: %v", err)
	}
	for _, want := range []string{"\"Alpha\"", "\"Bravo\"", "Alpha barrels", "Bravo container"} {
		if !strings.Contains(mission, want) {
			t.Fatalf("mission without MOOSE is missing %q", want)
		}
	}
}
