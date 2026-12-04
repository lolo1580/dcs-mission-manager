package srs

import (
	"fmt"
	"math"

	"dcsmanager/internal/model"
)

// LandingPhrase renders the radio call for one touchdown.
func LandingPhrase(l model.Landing, lang string) string {
	name := l.Callsign
	if name == "" {
		name = l.PilotName
	}
	if name == "" {
		name = "Range"
	}
	airfield := l.Airfield
	if airfield == "" {
		if hasPrefixFold(lang, "fr") {
			airfield = "l'aérodrome"
		} else {
			airfield = "the airfield"
		}
	}
	fpm := math.Round(l.SinkFpm)
	roll := math.Round(math.Abs(l.RollDeg))
	if hasPrefixFold(lang, "fr") {
		text := fmt.Sprintf("%s, atterrissage, %.0f pieds par minute, roulis %.0f degrés, %s, %s.",
			name, fpm, roll, airfield, landingGradeFR(l.Grade))
		if l.Bounced {
			text = text[:len(text)-1] + ", avec rebond."
		}
		return text
	}
	text := fmt.Sprintf("%s, landing, %.0f feet per minute, roll %.0f degrees, %s, %s landing.",
		name, fpm, roll, airfield, landingGradeEN(l.Grade))
	if l.Bounced {
		text = text[:len(text)-1] + ", with a bounce."
	}
	return text
}

func hasPrefixFold(value, prefix string) bool {
	if len(value) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		a, b := value[i], prefix[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

func landingGradeFR(grade string) string {
	switch grade {
	case "excellent":
		return "excellent atterrissage"
	case "good":
		return "bon atterrissage"
	case "fair":
		return "atterrissage moyen"
	case "poor":
		return "atterrissage à reprendre"
	default:
		return "atterrissage dur"
	}
}

func landingGradeEN(grade string) string {
	switch grade {
	case "excellent":
		return "excellent"
	case "good":
		return "good"
	case "fair":
		return "fair"
	case "poor":
		return "poor"
	default:
		return "hard"
	}
}
