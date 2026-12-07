// Package missiongen creates playable DCS .miz missions from an embedded
// template. It places one player aircraft over an airfield, injects a flight
// route and, for training missions, the DCS Manager range script with the
// requested target coordinates.
package missiongen

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"dcsmanager/internal/luafiles"
)

//go:embed templates/*
var templates embed.FS

// Target is one virtual bombing/rocket target. MOOSE RANGE scores impacts
// against the coordinate; it does not need a physical object in the mission.
type Target struct {
	Name     string  `json:"name"`
	Lat      float64 `json:"lat"`
	Lng      float64 `json:"lng"`
	GoodHitM float64 `json:"goodHitM,omitempty"`
}

// Params describes one mission to generate.
type Params struct {
	Name      string
	Theatre   string
	Aircraft  string
	Airfield  string
	StartLat  float64
	StartLng  float64
	AltitudeM float64
	SpeedMps  float64
	Targets   []Target
	CenterLat float64
	CenterLng float64
	RadiusM   float64
	RangeName string
	Training  bool
	// MooseLua is the optional MOOSE source. When empty the mission is still
	// generated, but the range script cannot score passes.
	MooseLua string
	// MissionDir is normally Saved Games\DCS\Missions.
	MissionDir string
}

// Result reports the generated file. Path is a neutral display path; LocalPath
// keeps the real filesystem path for the manager only and is never serialized.
type Result struct {
	Path      string `json:"path"`
	LocalPath string `json:"-"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Warning   string `json:"warning,omitempty"`
}

// Generate writes one .miz and returns its path. An existing file is never
// overwritten: a numeric suffix is added until a free name is found.
func Generate(p Params) (Result, error) {
	if strings.TrimSpace(p.Name) == "" {
		return Result{}, fmt.Errorf("mission name is required")
	}
	if strings.TrimSpace(p.Aircraft) == "" {
		p.Aircraft = "FA-18C_hornet"
	}
	if p.AltitudeM <= 0 {
		p.AltitudeM = 2500
	}
	if p.SpeedMps <= 0 {
		p.SpeedMps = 180
	}
	if p.RadiusM <= 0 {
		p.RadiusM = 5000
	}
	if p.RangeName == "" {
		p.RangeName = "DCS Manager Range"
	}
	if p.MissionDir == "" {
		return Result{}, fmt.Errorf("mission directory is not configured")
	}

	startX, startY, err := ToMission(p.Theatre, p.StartLat, p.StartLng)
	if err != nil {
		return Result{}, err
	}
	centerX, centerY, err := ToMission(p.Theatre, p.CenterLat, p.CenterLng)
	if err != nil {
		return Result{}, err
	}
	rangeScript, err := buildRangeScript(p)
	if err != nil {
		return Result{}, err
	}
	staticTargets, err := buildStaticTargets(p)
	if err != nil {
		return Result{}, err
	}
	warning := ""
	if p.Training && strings.TrimSpace(p.MooseLua) == "" {
		warning = "MOOSE.lua is not configured; the mission is playable but range scoring is inactive. Set DCSMANAGER_MOOSE_LUA."
	}

	briefing := buildBriefing(p)
	blueTask := buildBlueTask(p)

	mission, err := renderTemplate("templates/mission.lua", map[string]string{
		"__DCSM_PLAYER_GROUP__":   sanitizeToken(p.Name),
		"__DCSM_AIRCRAFT__":       p.Aircraft,
		"__DCSM_START_X__":        ftoa(startX),
		"__DCSM_START_Y__":        ftoa(startY),
		"__DCSM_WAYPOINT_X__":     ftoa(centerX),
		"__DCSM_WAYPOINT_Y__":     ftoa(centerY),
		"__DCSM_ALT__":            ftoa(p.AltitudeM),
		"__DCSM_SPEED__":          ftoa(p.SpeedMps),
		"__DCSM_THEATRE__":        p.Theatre,
		"__DCSM_MAP_X__":          ftoa(startX),
		"__DCSM_MAP_Y__":          ftoa(startY),
		"__DCSM_STATIC_TARGETS__": staticTargets,
	})
	if err != nil {
		return Result{}, err
	}
	dictionary, err := renderDictionary(briefing, blueTask, p.Training)
	if err != nil {
		return Result{}, err
	}
	options, err := templates.ReadFile("templates/options.lua")
	if err != nil {
		return Result{}, err
	}
	warehouses, err := templates.ReadFile("templates/warehouses.lua")
	if err != nil {
		return Result{}, err
	}
	mapResource, err := templates.ReadFile("templates/mapResource.lua")
	if err != nil {
		return Result{}, err
	}
	theatre, err := renderTemplate("templates/theatre.txt", map[string]string{"__DCSM_THEATRE__": p.Theatre})
	if err != nil {
		return Result{}, err
	}

	if err := os.MkdirAll(p.MissionDir, 0o755); err != nil {
		return Result{}, err
	}
	path, err := uniquePath(p.MissionDir, sanitizeFilename(p.Name))
	if err != nil {
		return Result{}, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := []struct {
		name string
		data []byte
	}{
		{"mission", mission},
		{"options", options},
		{"warehouses", warehouses},
		{"theatre", theatre},
		{"l10n/DEFAULT/dictionary", dictionary},
		{"l10n/DEFAULT/mapResource", mapResource},
		// The range script is a DO SCRIPT FILE, not a dictionary string:
		// DCS truncates huge DO SCRIPT strings, which breaks MOOSE loading.
		{"l10n/DEFAULT/dcsmanager-range.lua", []byte(rangeScript)},
	}
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			return Result{}, err
		}
		if _, err := w.Write(f.data); err != nil {
			return Result{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return Result{}, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return Result{}, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return Result{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Result{}, err
	}
	display := filepath.Join("Saved Games", "DCS", "Missions", filepath.Base(path))
	return Result{
		Path: display, LocalPath: path, Name: strings.TrimSuffix(filepath.Base(path), ".miz"),
		Size: info.Size(), Warning: warning,
	}, nil
}

func renderTemplate(name string, values map[string]string) ([]byte, error) {
	raw, err := templates.ReadFile(name)
	if err != nil {
		return nil, err
	}
	text := string(raw)
	for old, value := range values {
		text = strings.ReplaceAll(text, old, value)
	}
	if strings.Contains(text, "__DCSM_") {
		return nil, fmt.Errorf("template %s still contains a placeholder", name)
	}
	return []byte(text), nil
}

func renderDictionary(briefing, blueTask string, training bool) ([]byte, error) {
	raw, err := templates.ReadFile("templates/dictionary.lua")
	if err != nil {
		return nil, err
	}
	text := string(raw)
	flag := "DCSM_TRAINING = false"
	if training {
		flag = "DCSM_TRAINING = true"
	}
	text = strings.ReplaceAll(text, `"__DCSM_TRAINING_FLAG__"`, luaQuote(flag))
	text = strings.ReplaceAll(text, `"__DCSM_DESCRIPTION__"`, luaQuote(briefing))
	text = strings.ReplaceAll(text, `"__DCSM_BLUE_TASK__"`, luaQuote(blueTask))
	if strings.Contains(text, "__DCSM_") {
		return nil, fmt.Errorf("dictionary template still contains a placeholder")
	}
	return []byte(text), nil
}

func buildRangeScript(p Params) (string, error) {
	if !p.Training {
		return "env.info('DCS Manager: free flight mission, range script disabled')", nil
	}
	raw, ok := luafiles.Get("Missions/dcsmanager-range.lua")
	if !ok {
		return "", fmt.Errorf("embedded range mission script is missing")
	}
	var b strings.Builder
	b.WriteString("-- Generated by DCS Manager\n")
	if strings.TrimSpace(p.MooseLua) != "" {
		b.WriteString("-- MOOSE\n")
		b.WriteString(p.MooseLua)
		b.WriteString("\n")
	}
	b.WriteString("DCSM_TRAINING = true\n")
	b.WriteString("DCSM_RANGE_CONFIG = ")
	b.WriteString(rangeConfigLua(p))
	b.WriteString("\n")
	b.Write(raw)
	return b.String(), nil
}

func rangeConfigLua(p Params) string {
	var b strings.Builder
	b.WriteString("{\n")
	b.WriteString("  enabled = true,\n")
	b.WriteString(`  host = "127.0.0.1",` + "\n")
	b.WriteString("  port = 5005,\n")
	b.WriteString("  landingPort = 5006,\n")
	b.WriteString("  name = " + luaQuote(p.RangeName) + ",\n")
	b.WriteString("  center = { lat = " + ftoa(p.CenterLat) + ", lng = " + ftoa(p.CenterLng) + " },\n")
	b.WriteString("  radius = " + ftoa(p.RadiusM) + ",\n")
	b.WriteString("  goodHitM = 50,\n")
	b.WriteString("  scoreDistanceM = " + ftoa(math.Max(p.RadiusM, 3000)) + ",\n")
	b.WriteString("  trackRockets = true,\n")
	b.WriteString("  trainingMissions = { " + luaQuote(p.Name) + " },\n")
	b.WriteString("  targets = {\n")
	for _, t := range p.Targets {
		b.WriteString("    { name = " + luaQuote(t.Name) + ", lat = " + ftoa(t.Lat) + ", lng = " + ftoa(t.Lng))
		if t.GoodHitM > 0 {
			b.WriteString(", goodHitM = " + ftoa(t.GoodHitM))
		}
		b.WriteString(" },\n")
	}
	b.WriteString("  },\n")
	b.WriteString("}\n")
	return b.String()
}

// buildStaticTargets returns the Lua fragment added to the red country. The
// objects are always placed, with or without MOOSE: the range script only
// scores passes, it never creates physical targets.
func buildStaticTargets(p Params) (string, error) {
	if !p.Training || len(p.Targets) == 0 {
		return "", nil
	}
	type object struct {
		kind    string
		shape   string
		heading float64
		offsetX float64
		offsetY float64
	}
	objects := []object{
		{kind: "Warehouse", shape: "sklad", heading: 0, offsetX: 0, offsetY: 0},
		{kind: "Container red 1", shape: "konteiner_red1", heading: 0.4, offsetX: 12, offsetY: 8},
		{kind: "Oil Barrel", shape: "M92_Oilbarrel", heading: 1.1, offsetX: 10, offsetY: -9},
	}
	var b strings.Builder
	b.WriteString(",\n\t\t\t\t\t[\"static\"]=\n\t\t\t\t\t{\n\t\t\t\t\t\t[\"group\"]=\n\t\t\t\t\t\t{\n")
	for i, t := range p.Targets {
		x, y, err := ToMission(p.Theatre, t.Lat, t.Lng)
		if err != nil {
			return "", err
		}
		groupID := 1000 + i*10
		for j, o := range objects {
			name := t.Name
			switch j {
			case 1:
				name = t.Name + " container"
			case 2:
				name = t.Name + " barrels"
			}
			ox := x + o.offsetX
			oy := y + o.offsetY
			id := groupID + j
			unitID := 10000 + i*10 + j
			fmt.Fprintf(&b, "\t\t\t\t\t\t\t[%d]=\n\t\t\t\t\t\t\t{\n", id)
			b.WriteString("\t\t\t\t\t\t\t\t[\"dead\"]=false,\n")
			fmt.Fprintf(&b, "\t\t\t\t\t\t\t\t[\"groupId\"]=%d,\n", id)
			b.WriteString("\t\t\t\t\t\t\t\t[\"heading\"]=" + ftoa(o.heading) + ",\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"hidden\"]=false,\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"hiddenOnMFD\"]=false,\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"hiddenOnPlanner\"]=false,\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"linkOffset\"]=false,\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"name\"]=" + luaQuote(name) + ",\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"route\"]={[\"points\"]={[1]={\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t[\"action\"]=\"\",[\"alt\"]=0,[\"formation_template\"]=\"\",[\"name\"]=\"\",\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t[\"speed\"]=0,[\"type\"]=\"\",\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t[\"x\"]=" + ftoa(ox) + ",[\"y\"]=" + ftoa(oy) + "\n")
			b.WriteString("\t\t\t\t\t\t\t\t}}},\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"units\"]={\n\t\t\t\t\t\t\t\t\t[1]={\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"canCargo\"]=false,\n")
			if o.kind == "Warehouse" {
				b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"category\"]=\"Warehouses\",\n")
			}
			b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"heading\"]=" + ftoa(o.heading) + ",\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"name\"]=" + luaQuote(name) + ",\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"rate\"]=100,\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"shape_name\"]=" + luaQuote(o.shape) + ",\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"type\"]=" + luaQuote(o.kind) + ",\n")
			fmt.Fprintf(&b, "\t\t\t\t\t\t\t\t\t\t[\"unitId\"]=%d,\n", unitID)
			b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"x\"]=" + ftoa(ox) + ",\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t\t[\"y\"]=" + ftoa(oy) + "\n")
			b.WriteString("\t\t\t\t\t\t\t\t\t}\n\t\t\t\t\t\t\t\t},\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"x\"]=" + ftoa(ox) + ",\n")
			b.WriteString("\t\t\t\t\t\t\t\t[\"y\"]=" + ftoa(oy) + "\n")
			b.WriteString("\t\t\t\t\t\t\t},\n")
		}
	}
	b.WriteString("\t\t\t\t\t\t}\n\t\t\t\t\t}")
	return b.String(), nil
}

func buildBriefing(p Params) string {
	var b strings.Builder
	b.WriteString("DCS MANAGER - ")
	b.WriteString(strings.ToUpper(p.Name))
	b.WriteString("\n\n")
	b.WriteString("Aircraft: " + p.Aircraft + "\n")
	b.WriteString("Theatre: " + p.Theatre + "\n")
	b.WriteString("Departure: " + p.Airfield + "\n")
	if p.Training {
		b.WriteString("Range: " + p.RangeName + "\n")
		b.WriteString(fmt.Sprintf("Range centre: %s, radius %.0f m\n", FormatCoord(p.CenterLat, p.CenterLng), p.RadiusM))
		b.WriteString("\nTARGETS\n")
		for i, t := range p.Targets {
			b.WriteString(fmt.Sprintf("%d. %s - %s", i+1, t.Name, FormatCoord(t.Lat, t.Lng)))
			if t.GoodHitM > 0 {
				b.WriteString(fmt.Sprintf(" - good hit %.0f m", t.GoodHitM))
			}
			b.WriteString("\n")
		}
		b.WriteString("\nTargets are visible as buildings, containers and barrels at these coordinates.\n")
		b.WriteString("The F10 radio menu (Other -> On the Range) can mark the targets with smoke.\n")
	} else {
		b.WriteString("Navigation waypoint: " + FormatCoord(p.CenterLat, p.CenterLng) + "\n")
	}
	b.WriteString("\nStart in flight at the departure airfield. Adjust weapons and fuel in the mission editor if needed.\n")
	return b.String()
}

func buildBlueTask(p Params) string {
	if !p.Training {
		return "Free flight from " + p.Airfield
	}
	return fmt.Sprintf("Training range: %d target(s), %s", len(p.Targets), p.RangeName)
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer(
		"\\", "-", "/", "-", ":", "-", "*", "-", "?", "-",
		`"`, "-", "<", "-", ">", "-", "|", "-",
	)
	cleaned := strings.TrimSpace(replacer.Replace(name))
	cleaned = strings.Trim(cleaned, ". ")
	if cleaned == "" {
		cleaned = "DCS Manager Mission"
	}
	runes := []rune(cleaned)
	if len(runes) > 80 {
		cleaned = string(runes[:80])
	}
	return cleaned + ".miz"
}

func sanitizeToken(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, name)
	cleaned = strings.Trim(cleaned, "_")
	if cleaned == "" {
		cleaned = "DCSM_Player"
	}
	return cleaned
}

func uniquePath(dir, filename string) (string, error) {
	base := strings.TrimSuffix(filename, ".miz")
	for i := 0; i < 1000; i++ {
		name := base + ".miz"
		if i > 0 {
			name = fmt.Sprintf("%s (%d).miz", base, i+1)
		}
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("could not find a free mission name in %s", dir)
}

func ftoa(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func luaQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 32 {
				b.WriteString(fmt.Sprintf(`\%03d`, r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
