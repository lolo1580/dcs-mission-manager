package srs

import (
	"strings"
	"testing"

	"dcsmanager/internal/model"
)

func landingFixture() model.Landing {
	return model.Landing{
		Callsign: "Colt 1-1",
		Airfield: "Kutaisi",
		SinkFpm:  236.2,
		RollDeg:  -2.4,
		Grade:    "excellent",
	}
}

func TestLandingPhraseEnglish(t *testing.T) {
	text := LandingPhrase(landingFixture(), "en-US")
	for _, want := range []string{"Colt 1-1", "236 feet per minute", "roll 2 degrees", "Kutaisi", "excellent landing"} {
		if !strings.Contains(text, want) {
			t.Fatalf("phrase = %q, missing %q", text, want)
		}
	}
}

func TestLandingPhraseFrenchAndBounce(t *testing.T) {
	item := landingFixture()
	item.Bounced = true
	text := LandingPhrase(item, "fr-FR")
	for _, want := range []string{"atterrissage", "236 pieds par minute", "roulis 2 degrés", "avec rebond"} {
		if !strings.Contains(text, want) {
			t.Fatalf("phrase = %q, missing %q", text, want)
		}
	}
}

func TestLandingPhraseFallsBackToPilotAndAirfield(t *testing.T) {
	text := LandingPhrase(model.Landing{PilotName: "Cellar", SinkFpm: 100}, "en")
	if !strings.Contains(text, "Cellar") || !strings.Contains(text, "the airfield") {
		t.Fatalf("phrase = %q", text)
	}
	french := LandingPhrase(model.Landing{PilotName: "Cellar", SinkFpm: 100}, "fr")
	if !strings.Contains(french, "l'aérodrome") {
		t.Fatalf("french phrase = %q", french)
	}
}
