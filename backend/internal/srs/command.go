package srs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"dcsmanager/internal/model"
)

// ParseCoalition maps the documented names to the SRS numeric coalition:
// 0 spectator, 1 red, 2 blue. Unknown values fall back to blue.
func ParseCoalition(v string) int {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "spectator", "spectators", "spectator's":
		return 0
	case "1", "red":
		return 1
	case "2", "blue":
		return 2
	default:
		return 2
	}
}

// DetectExe looks for DCS-SR-ExternalAudio.exe in the usual SRS install
// locations. DCSMANAGER_SRS_EXE always wins.
func DetectExe() string {
	if v := strings.TrimSpace(os.Getenv("DCSMANAGER_SRS_EXE")); v != "" {
		return v
	}
	roots := []string{
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"),
	}
	names := []string{
		"DCS-SimpleRadio-Standalone",
		"DCS-SRS",
		"DCS-SimpleRadio-Standalone (SRS)",
	}
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		for _, name := range names {
			candidate := filepath.Join(root, name, "DCS-SR-ExternalAudio.exe")
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

// commandArgs builds the external audio tool command line. The order follows
// the DCS-SimpleTextToSpeech reference: options first, then -t or -i last.
func (c Config) commandArgs(ann *Announcement, text, audio string) []string {
	args := []string{
		"-f", c.Freq,
		"-m", strings.ToUpper(c.Modulation),
		"-c", strconv.Itoa(c.Coalition),
		"-p", strconv.Itoa(c.Port),
		"-n", c.Name,
		"-h",
	}
	if c.Voice != "" {
		args = append(args, "-V", c.Voice)
	} else {
		if c.Lang != "" {
			args = append(args, "-l", c.Lang)
		}
		if c.Gender != "" {
			args = append(args, "-g", c.Gender)
		}
	}
	if c.Speed != 0 && c.Speed != 1 {
		args = append(args, "-s", formatNumber(c.Speed))
	}
	if c.Volume > 0 && c.Volume != 1 {
		args = append(args, "-v", formatNumber(c.Volume))
	}
	if c.TransmitAtTarget && ann != nil {
		if lat, lng, ok := transmitPoint(ann.Pass); ok {
			args = append(args, "-L", formatCoord(lat), "-O", formatCoord(lng), "-A", "0")
		}
	}
	if audio != "" {
		args = append(args, "-i", audio)
	} else {
		args = append(args, "-t", text)
	}
	return args
}

func transmitPoint(p model.RangePass) (lat, lng float64, ok bool) {
	if p.ImpactLat != nil && p.ImpactLng != nil {
		return *p.ImpactLat, *p.ImpactLng, true
	}
	if p.TargetLat != nil && p.TargetLng != nil {
		return *p.TargetLat, *p.TargetLng, true
	}
	return 0, 0, false
}

func formatNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatCoord(v float64) string {
	return strconv.FormatFloat(v, 'f', 6, 64)
}
