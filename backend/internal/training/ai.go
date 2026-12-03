package training

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"dcsmanager/internal/llm"
	"dcsmanager/internal/model"
)

// Comment is the persisted AI sentence for one pass.
type Comment struct {
	Text      string
	Model     string
	TokensIn  int
	TokensOut int
	Latency   time.Duration
}

// Commenter generates one short instructor sentence for a pass.
type Commenter interface {
	Comment(ctx context.Context, session model.RangeSession, pass model.RangePass) (Comment, error)
}

// LLMCommenter adapts the LiteLLM client to the training pipeline.
type LLMCommenter struct {
	client *llm.Client
	lang   string
}

// NewLLMCommenter creates a commenter. lang is "fr" or "en".
func NewLLMCommenter(client *llm.Client, lang string) *LLMCommenter {
	return &LLMCommenter{client: client, lang: strings.ToLower(lang)}
}

func (c *LLMCommenter) Comment(ctx context.Context, session model.RangeSession, pass model.RangePass) (Comment, error) {
	system, user := c.prompt(session, pass)
	res, err := c.client.Comment(ctx, system, user)
	if err != nil {
		return Comment{}, err
	}
	return Comment{
		Text:      res.Text,
		Model:     res.Model,
		TokensIn:  res.PromptTokens,
		TokensOut: res.CompletionTokens,
		Latency:   res.Latency,
	}, nil
}

func (c *LLMCommenter) prompt(session model.RangeSession, pass model.RangePass) (string, string) {
	french := strings.HasPrefix(c.lang, "fr")
	var system string
	if french {
		system = "Tu es un instructeur de tir militaire. Réponds en une seule phrase concise (120 caractères maximum), sans guillemets, en conservant tous les chiffres. Ton factuel, pas de félicitations excessives."
	} else {
		system = "You are a military gunnery instructor. Answer with one concise sentence (maximum 120 characters), no quotes, keeping every number. Factual tone, no excessive praise."
	}

	aircraft := pass.Aircraft
	if aircraft == "" {
		aircraft = session.Aircraft
	}
	pilot := pass.Callsign
	if pilot == "" {
		pilot = pass.PilotName
	}
	var b strings.Builder
	if french {
		fmt.Fprintf(&b, "Pilote %s, appareil %s, arme %s. ", pilot, aircraft, pass.WeaponName)
	} else {
		fmt.Fprintf(&b, "Pilot %s, aircraft %s, weapon %s. ", pilot, aircraft, pass.WeaponName)
	}
	if pass.WeaponKind == "gun" {
		if french {
			fmt.Fprintf(&b, "Canon : %d coups tirés, %d au but, précision %.0f %%. Passe %s.",
				pass.RoundsFired, pass.RoundsHit, pass.HitPct, validTextFR(pass.Valid))
		} else {
			fmt.Fprintf(&b, "Gun: %d rounds fired, %d hits, %.0f%% accuracy. Pass %s.",
				pass.RoundsFired, pass.RoundsHit, pass.HitPct, validTextEN(pass.Valid))
		}
		return system, b.String()
	}
	clock := ClockHour(pass.BearingDeg - pass.HeadingDeg)
	if french {
		fmt.Fprintf(&b, "Distance au centre %.0f mètres, %d heures, note %s", math.Round(pass.DistanceM), clock, qualityText(pass.Quality, true))
		if pass.DiveAngleDeg != 0 {
			fmt.Fprintf(&b, ", piqué %.0f degrés", math.Abs(pass.DiveAngleDeg))
		}
		if pass.AltReleaseM > 0 {
			fmt.Fprintf(&b, ", altitude de largage %.0f mètres", pass.AltReleaseM)
		}
		if pass.IASReleaseMs > 0 {
			fmt.Fprintf(&b, ", vitesse %.0f mètres par seconde", pass.IASReleaseMs)
		}
		b.WriteString(".")
	} else {
		fmt.Fprintf(&b, "Distance %.0f metres, %d o'clock, grade %s", math.Round(pass.DistanceM), clock, qualityText(pass.Quality, false))
		if pass.DiveAngleDeg != 0 {
			fmt.Fprintf(&b, ", %.0f degree dive", math.Abs(pass.DiveAngleDeg))
		}
		if pass.AltReleaseM > 0 {
			fmt.Fprintf(&b, ", release altitude %.0f metres", pass.AltReleaseM)
		}
		if pass.IASReleaseMs > 0 {
			fmt.Fprintf(&b, ", speed %.0f metres per second", pass.IASReleaseMs)
		}
		b.WriteString(".")
	}
	return system, b.String()
}

func qualityText(q string, french bool) string {
	if french {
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

func validTextFR(valid bool) string {
	if valid {
		return "valide"
	}
	return "invalide"
}

func validTextEN(valid bool) string {
	if valid {
		return "valid"
	}
	return "invalid"
}
