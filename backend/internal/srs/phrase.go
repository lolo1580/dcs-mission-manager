package srs

import (
	"fmt"
	"math"
	"strings"

	"dcsmanager/internal/model"
)

// Announcement is one scored pass ready to be spoken.
type Announcement struct {
	Session model.RangeSession
	Pass    model.RangePass
}

// Phrase renders the concise military radio phrase for one pass.
//
// Examples:
//
//	"Cellar, impact à 96 mètres, 2 heures, passe excellente."
//	"Cellar, rafale, 12 coups sur 30, précision 40 pour cent, passe moyenne."
func Phrase(a Announcement, lang string) string {
	p := a.Pass
	// The AI sentence is already phrased for the radio; use it verbatim.
	if comment := strings.TrimSpace(p.AIComment); comment != "" {
		if strings.HasSuffix(comment, ".") || strings.HasSuffix(comment, "!") || strings.HasSuffix(comment, "?") {
			return comment
		}
		return comment + "."
	}
	name := Callsign(a)
	if strings.HasPrefix(strings.ToLower(lang), "fr") {
		if p.WeaponKind == "gun" {
			return fmt.Sprintf("%s, rafale, %d coups sur %d, précision %.0f pour cent, passe %s.",
				name, p.RoundsHit, p.RoundsFired, p.HitPct, qualityFR(p.Quality))
		}
		phrase := fmt.Sprintf("%s, impact à %.0f mètres, %s, passe %s",
			name, math.Round(p.DistanceM), clockFR(relativeBearing(p)), qualityFR(p.Quality))
		if p.DiveAngleDeg != 0 {
			phrase += fmt.Sprintf(", angle %.0f degrés", math.Abs(p.DiveAngleDeg))
		}
		return phrase + "."
	}
	if p.WeaponKind == "gun" {
		return fmt.Sprintf("%s, strafe, %d hits out of %d, %.0f percent accuracy, %s pass.",
			name, p.RoundsHit, p.RoundsFired, p.HitPct, qualityEN(p.Quality))
	}
	phrase := fmt.Sprintf("%s, impact %.0f metres, %s o'clock, %s pass",
		name, math.Round(p.DistanceM), clockEN(relativeBearing(p)), qualityEN(p.Quality))
	if p.DiveAngleDeg != 0 {
		phrase += fmt.Sprintf(", %.0f degree dive", math.Abs(p.DiveAngleDeg))
	}
	return phrase + "."
}

// AggregatePhrase summarises a burst of passes from the same pilot as one radio
// call, so a rocket salvo does not queue twelve separate sentences.
func AggregatePhrase(batch []Announcement, lang string) string {
	if len(batch) == 0 {
		return ""
	}
	name := Callsign(batch[len(batch)-1])
	french := strings.HasPrefix(strings.ToLower(lang), "fr")
	count := len(batch)

	var distances []float64
	var gunRounds, gunHits int
	for _, a := range batch {
		if a.Pass.WeaponKind == "gun" {
			gunRounds += a.Pass.RoundsFired
			gunHits += a.Pass.RoundsHit
			continue
		}
		distances = append(distances, a.Pass.DistanceM)
	}

	meanDistance, best := 0.0, 0.0
	if len(distances) > 0 {
		sum := 0.0
		best = distances[0]
		for _, d := range distances {
			sum += d
			if d < best {
				best = d
			}
		}
		meanDistance = sum / float64(len(distances))
	}
	gunPct := 0.0
	if gunRounds > 0 {
		gunPct = float64(gunHits) / float64(gunRounds) * 100
	}

	quality := qualityFR(qualityForMean(meanDistance, gunPct, len(distances) == 0))
	if !french {
		quality = qualityEN(qualityForMean(meanDistance, gunPct, len(distances) == 0))
	}

	if french {
		switch {
		case len(distances) == 0:
			return fmt.Sprintf("%s, salve de %d passes, précision canon %.0f pour cent, passe %s.",
				name, count, gunPct, quality)
		case gunRounds == 0:
			return fmt.Sprintf("%s, salve de %d passes, distance moyenne %.0f mètres, meilleure %.0f mètres, passe %s.",
				name, count, meanDistance, best, quality)
		default:
			return fmt.Sprintf("%s, salve de %d passes, distance moyenne %.0f mètres, canon %.0f pour cent, passe %s.",
				name, count, meanDistance, gunPct, quality)
		}
	}
	switch {
	case len(distances) == 0:
		return fmt.Sprintf("%s, salvo of %d passes, gun accuracy %.0f percent, %s pass.",
			name, count, gunPct, quality)
	case gunRounds == 0:
		return fmt.Sprintf("%s, salvo of %d passes, average distance %.0f metres, best %.0f metres, %s pass.",
			name, count, meanDistance, best, quality)
	default:
		return fmt.Sprintf("%s, salvo of %d passes, average distance %.0f metres, gun %.0f percent, %s pass.",
			name, count, meanDistance, gunPct, quality)
	}
}

// Callsign picks the radio callsign, then the pilot name, then a generic label.
func Callsign(a Announcement) string {
	for _, value := range []string{a.Pass.Callsign, a.Pass.PilotName, a.Session.PilotName} {
		if v := strings.TrimSpace(value); v != "" {
			return v
		}
	}
	return "Range"
}

// relativeBearing is the impact direction relative to the aircraft nose. The
// clock call ("2 o'clock") is meaningless as an absolute bearing: a pass
// heading west with the impact due west is 12 o'clock, not 9.
func relativeBearing(p model.RangePass) float64 {
	return p.BearingDeg - p.HeadingDeg
}

// ClockHour converts a bearing into the radio clock position (1..12).
func ClockHour(bearingDeg float64) int {
	hour := int(math.Round(bearingDeg/30)) % 12
	if hour <= 0 {
		hour += 12
	}
	return hour
}

func clockFR(bearing float64) string {
	hour := ClockHour(bearing)
	if hour == 1 {
		return "1 heure"
	}
	return fmt.Sprintf("%d heures", hour)
}

func clockEN(bearing float64) string {
	return fmt.Sprintf("%d", ClockHour(bearing))
}

func qualityFR(q string) string {
	switch q {
	case "excellent":
		return "excellente"
	case "good":
		return "bonne"
	case "fair":
		return "moyenne"
	case "poor":
		return "à reprendre"
	case "miss":
		return "hors critère"
	default:
		return "non notée"
	}
}

func qualityEN(q string) string {
	switch q {
	case "excellent":
		return "excellent"
	case "good":
		return "good"
	case "fair":
		return "fair"
	case "poor":
		return "poor"
	case "miss":
		return "miss"
	default:
		return "unscored"
	}
}

func qualityForMean(meanDistance, gunPct float64, gunOnly bool) string {
	if gunOnly {
		switch {
		case gunPct >= 80:
			return "excellent"
		case gunPct >= 60:
			return "good"
		case gunPct >= 40:
			return "fair"
		case gunPct > 0:
			return "poor"
		default:
			return "miss"
		}
	}
	switch {
	case meanDistance <= 25:
		return "excellent"
	case meanDistance <= 50:
		return "good"
	case meanDistance <= 100:
		return "fair"
	case meanDistance <= 200:
		return "poor"
	default:
		return "miss"
	}
}
