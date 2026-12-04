package srs

import (
	"strings"
	"testing"

	"dcsmanager/internal/model"
)

func samplePass() model.RangePass {
	return model.RangePass{
		WeaponKind:   "bomb",
		WeaponName:   "Mk 118",
		Callsign:     "Colt 1-1",
		PilotName:    "Cellar",
		DistanceM:    96.4,
		BearingDeg:   60,
		HeadingDeg:   0,
		DiveAngleDeg: -32,
		Quality:      "excellent",
	}
}

func TestPhraseBombFrench(t *testing.T) {
	text := Phrase(Announcement{Pass: samplePass()}, "fr-FR")
	for _, want := range []string{"Colt 1-1", "impact à 96 mètres", "2 heures", "excellente", "angle 32 degrés"} {
		if !strings.Contains(text, want) {
			t.Fatalf("phrase %q missing %q", text, want)
		}
	}
}

func TestPhraseBombEnglish(t *testing.T) {
	text := Phrase(Announcement{Pass: samplePass()}, "en-US")
	for _, want := range []string{"Colt 1-1", "impact 96 metres", "2 o'clock", "excellent"} {
		if !strings.Contains(text, want) {
			t.Fatalf("phrase %q missing %q", text, want)
		}
	}
}

func TestPhraseClockIsRelativeToHeading(t *testing.T) {
	p := samplePass()
	p.BearingDeg = 270 // due west from the target
	p.HeadingDeg = 270 // attack heading west: impact straight ahead
	p.DiveAngleDeg = 0
	if text := Phrase(Announcement{Pass: p}, "fr-FR"); !strings.Contains(text, "12 heures") {
		t.Fatalf("centred impact = %q, want 12 heures", text)
	}
	p.BearingDeg = 180 // impact to the left of a westbound attack
	if text := Phrase(Announcement{Pass: p}, "fr-FR"); !strings.Contains(text, "9 heures") {
		t.Fatalf("left impact = %q, want 9 heures", text)
	}
}

func TestPhraseUsesAIComment(t *testing.T) {
	p := samplePass()
	p.AIComment = "Impact trop long, corrige de vingt mètres"
	text := Phrase(Announcement{Pass: p}, "fr-FR")
	if text != "Impact trop long, corrige de vingt mètres." {
		t.Fatalf("phrase = %q", text)
	}
}

func TestPhraseGun(t *testing.T) {
	p := model.RangePass{WeaponKind: "gun", Callsign: "Colt 1-1", RoundsFired: 30, RoundsHit: 12, HitPct: 40, Quality: "fair"}
	text := Phrase(Announcement{Pass: p}, "fr-FR")
	for _, want := range []string{"rafale", "12 coups sur 30", "précision 40 pour cent", "moyenne"} {
		if !strings.Contains(text, want) {
			t.Fatalf("phrase %q missing %q", text, want)
		}
	}
}

func TestAggregatePhrase(t *testing.T) {
	first := samplePass()
	first.DistanceM = 20
	second := samplePass()
	second.DistanceM = 40
	text := AggregatePhrase([]Announcement{{Pass: first}, {Pass: second}}, "fr-FR")
	for _, want := range []string{"salve de 2 passes", "distance moyenne 30 mètres", "meilleure 20 mètres"} {
		if !strings.Contains(text, want) {
			t.Fatalf("aggregate %q missing %q", text, want)
		}
	}
}

func TestCommandArgsNative(t *testing.T) {
	cfg := Config{
		Enabled:         true,
		Freq:            "251.0",
		Modulation:      "AM",
		Coalition:       2,
		Port:            5002,
		Name:            "DCS Manager Range",
		Lang:            "fr-FR",
		TTS:             "native",
		Coalesce:        "aggregate",
		MinGap:          1,
		AggregateWindow: 1,
	}.withDefaults()
	line := strings.Join(cfg.commandArgs(nil, "impact 96 mètres", ""), " ")
	for _, want := range []string{
		"-f 251.0", "-m AM", "-c 2", "-p 5002", "-n DCS Manager Range", "-h",
		"-l fr-FR", "-t impact 96 mètres",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("command %q missing %q", line, want)
		}
	}
	if strings.Contains(line, "-i ") {
		t.Fatalf("native command should not use -i: %q", line)
	}
}

func TestCommandArgsAudioAndPosition(t *testing.T) {
	lat, lng := 42.301, 41.701
	p := model.RangePass{ImpactLat: &lat, ImpactLng: &lng}
	cfg := Config{
		Enabled:          true,
		Freq:             "251",
		Coalition:        2,
		Port:             5002,
		Name:             "Range",
		Lang:             "en-US",
		TTS:              "external",
		TransmitAtTarget: true,
		Volume:           0.5,
	}.withDefaults()
	line := strings.Join(cfg.commandArgs(&Announcement{Pass: p}, "text", `C:\tmp\a.wav`), " ")
	for _, want := range []string{"-L 42.301000", "-O 41.701000", "-A 0", "-i C:\\tmp\\a.wav", "-v 0.5"} {
		if !strings.Contains(line, want) {
			t.Fatalf("command %q missing %q", line, want)
		}
	}
	if strings.Contains(line, "-t ") {
		t.Fatalf("audio command should not use -t: %q", line)
	}
}

func TestParseCoalition(t *testing.T) {
	cases := map[string]int{"blue": 2, "2": 2, "red": 1, "1": 1, "spectator": 0, "0": 0, "nonsense": 2}
	for input, want := range cases {
		if got := ParseCoalition(input); got != want {
			t.Fatalf("ParseCoalition(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestTrainingOnlyMutesNonTraining(t *testing.T) {
	a := New(Config{Enabled: true, TrainingOnly: true})
	a.Announce(model.RangeSession{Training: false}, samplePass())
	if got := len(a.queue); got != 0 {
		t.Fatalf("non-training pass queued %d announcement(s)", got)
	}
	a.Announce(model.RangeSession{Training: true}, samplePass())
	if got := len(a.queue); got != 1 {
		t.Fatalf("training pass queued %d announcement(s)", got)
	}
	a.SayLanding(model.Landing{Training: false, SinkFpm: 200})
	if got := len(a.queue); got != 1 {
		t.Fatalf("non-training landing queued %d announcement(s)", got)
	}
	a.SayLanding(model.Landing{Training: true, SinkFpm: 200})
	if got := len(a.queue); got != 2 {
		t.Fatalf("training landing queued %d announcement(s)", got)
	}
}

func TestTrainingOnlyOffAllowsEverything(t *testing.T) {
	a := New(Config{Enabled: true})
	a.Announce(model.RangeSession{Training: false}, samplePass())
	if got := len(a.queue); got != 1 {
		t.Fatalf("queued %d announcement(s), want 1", got)
	}
}

func TestCoalescingHelpers(t *testing.T) {
	first := samplePass()
	first.DistanceM = 10
	second := samplePass()
	second.DistanceM = 20
	other := samplePass()
	other.Callsign = "Viper 2-1"
	other.DistanceM = 30

	latest := latestPerCallsign([]Announcement{{Pass: first}, {Pass: second}, {Pass: other}})
	if len(latest) != 2 {
		t.Fatalf("latest groups = %d, want 2", len(latest))
	}
	if latest[0].Pass.DistanceM != 20 {
		t.Fatalf("latest kept %v, want the last pass", latest[0].Pass.DistanceM)
	}

	groups := groupByCallsign([]Announcement{{Pass: first}, {Pass: second}, {Pass: other}})
	if len(groups) != 2 || len(groups[0]) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
}
