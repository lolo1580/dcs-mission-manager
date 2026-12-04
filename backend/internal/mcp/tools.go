package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Tool is one MCP tool declaration.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func toolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "range_overview",
			Description: "Aggregate training-range KPIs: sessions, passes, hit percentage, mean distance, CEP and grade distribution for bomb, rocket and gun passes.",
			InputSchema: object(map[string]any{
				"aircraft": prop("string", "Filter by DCS aircraft type, for example FA-18C_hornet."),
				"weapon":   prop("string", "Filter by weapon kind: bomb, rocket or gun."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include passes from the last N days."),
			}),
		},
		{
			Name:        "range_cep",
			Description: "Circular error probable (median miss distance) grouped by aircraft, weapon or pilot.",
			InputSchema: object(map[string]any{
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"weapon":   prop("string", "Filter by weapon kind: bomb, rocket or gun."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include passes from the last N days."),
				"groupBy":  prop("string", "Grouping: aircraft (default), weapon or pilot."),
			}),
		},
		{
			Name:        "range_recent_passes",
			Description: "Most recent passes with weapon, distance, quality, dive angle, release altitude/speed, target and impact coordinates.",
			InputSchema: object(map[string]any{
				"limit":    prop("integer", "Number of passes to return (default 20, maximum 500)."),
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"weapon":   prop("string", "Filter by weapon kind: bomb, rocket or gun."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include passes from the last N days."),
			}),
		},
		{
			Name:        "range_bias_analysis",
			Description: "Systematic miss analysis: mean along-track (long/short) and cross-track (left/right) error, plus distance by dive angle and release speed.",
			InputSchema: object(map[string]any{
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"weapon":   prop("string", "Filter by weapon kind: bomb, rocket or gun."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include passes from the last N days."),
			}),
		},
		{
			Name:        "range_debrief",
			Description: "Instructor-style debrief for the selected period: strengths, weaknesses and concrete corrections, in French or English.",
			InputSchema: object(map[string]any{
				"days":     prop("integer", "Only include passes from the last N days."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"lang":     prop("string", "Debrief language: fr (default) or en."),
			}),
		},
		{
			Name:        "get_recent_range_passes",
			Description: "Most recent passes with weapon, distance, grade, dive angle, release altitude/speed, AI comment and impact coordinates. Alias of range_recent_passes.",
			InputSchema: object(map[string]any{
				"limit":    prop("integer", "Number of passes to return (default 20, maximum 500)."),
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"weapon":   prop("string", "Filter by weapon kind: bomb, rocket or gun."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include passes from the last N days."),
			}),
		},
		{
			Name:        "analyze_weapon_accuracy",
			Description: "Combined weapon accuracy: CEP 50/90, mean distance, gun accuracy, long/short and left/right bias, by aircraft, weapon or pilot.",
			InputSchema: object(map[string]any{
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"weapon":   prop("string", "Filter by weapon kind: bomb, rocket or gun."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include passes from the last N days."),
				"groupBy":  prop("string", "Grouping: aircraft (default), weapon or pilot."),
			}),
		},
		{
			Name:        "debrief_last_session",
			Description: "Full debrief of the most recent training-range session: session metadata, passes with AI comments, CEP, bias, token usage and instructor text.",
			InputSchema: object(map[string]any{
				"lang": prop("string", "Debrief language: fr (default) or en."),
			}),
		},
		{
			Name:        "range_ai_usage",
			Description: "LiteLLM token consumption and latency for the range AI comments.",
			InputSchema: object(map[string]any{
				"days": prop("integer", "Only include calls from the last N days."),
			}),
		},
		{
			Name:        "landing_overview",
			Description: "Landing KPIs: touchdowns, average and best score, average sink rate, average roll and grade distribution.",
			InputSchema: object(map[string]any{
				"airfield": prop("string", "Filter by airfield or carrier name."),
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include touchdowns from the last N days."),
			}),
		},
		{
			Name:        "landing_recent",
			Description: "Most recent touchdowns with sink rate, roll, pitch, speed, airfield and score.",
			InputSchema: object(map[string]any{
				"limit":    prop("integer", "Number of touchdowns to return (default 20, maximum 500)."),
				"airfield": prop("string", "Filter by airfield or carrier name."),
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include touchdowns from the last N days."),
			}),
		},
		{
			Name:        "get_recent_landings",
			Description: "Most recent touchdowns with sink rate, roll, pitch, speed, airfield and score. Alias of landing_recent.",
			InputSchema: object(map[string]any{
				"limit":    prop("integer", "Number of touchdowns to return (default 20, maximum 500)."),
				"airfield": prop("string", "Filter by airfield or carrier name."),
				"aircraft": prop("string", "Filter by DCS aircraft type."),
				"pilot":    prop("string", "Filter by pilot or callsign."),
				"days":     prop("integer", "Only include touchdowns from the last N days."),
			}),
		},
	}
}

func object(properties map[string]any) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
}

func prop(kind, description string) map[string]any {
	return map[string]any{"type": kind, "description": description}
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]any) (string, error) {
	query := func(keys ...string) map[string]string {
		out := map[string]string{}
		for _, key := range keys {
			if v := argString(args, key); v != "" {
				out[key] = v
			}
		}
		return out
	}

	var (
		raw json.RawMessage
		err error
	)
	switch name {
	case "range_overview":
		raw, err = s.getJSON(ctx, "/api/range/overview", query("aircraft", "weapon", "pilot", "days"))
	case "range_cep":
		raw, err = s.getJSON(ctx, "/api/range/cep", query("aircraft", "weapon", "pilot", "days", "groupBy"))
	case "range_recent_passes", "get_recent_range_passes":
		q := query("aircraft", "weapon", "pilot", "days")
		limit := argString(args, "limit")
		if limit == "" {
			limit = "20"
		}
		q["limit"] = limit
		raw, err = s.getJSON(ctx, "/api/range/passes", q)
	case "range_bias_analysis":
		raw, err = s.getJSON(ctx, "/api/range/bias", query("aircraft", "weapon", "pilot", "days"))
	case "range_debrief":
		q := query("days", "pilot", "aircraft", "lang")
		if q["lang"] == "" {
			q["lang"] = "fr"
		}
		raw, err = s.getJSON(ctx, "/api/range/debrief", q)
	case "analyze_weapon_accuracy":
		raw, err = s.analyzeAccuracy(ctx, args)
	case "debrief_last_session":
		q := query("lang")
		if q["lang"] == "" {
			q["lang"] = "fr"
		}
		raw, err = s.getJSON(ctx, "/api/range/last-session", q)
	case "range_ai_usage":
		raw, err = s.getJSON(ctx, "/api/range/ai/usage", query("days"))
	case "landing_overview":
		raw, err = s.getJSON(ctx, "/api/landing/overview", query("aircraft", "pilot", "airfield", "days"))
	case "landing_recent", "get_recent_landings":
		q := query("aircraft", "pilot", "airfield", "days")
		limit := argString(args, "limit")
		if limit == "" {
			limit = "20"
		}
		q["limit"] = limit
		raw, err = s.getJSON(ctx, "/api/landing/recent", q)
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
	if err != nil {
		return "", err
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw), nil
	}
	pretty, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return string(raw), nil
	}
	return string(pretty), nil
}

// analyzeAccuracy merges the overview, CEP breakdown and bias into one tool
// result, so an agent gets the complete picture in a single call.
func (s *Server) analyzeAccuracy(ctx context.Context, args map[string]any) (json.RawMessage, error) {
	base := map[string]string{}
	for _, key := range []string{"aircraft", "weapon", "pilot", "days"} {
		if v := argString(args, key); v != "" {
			base[key] = v
		}
	}
	groupBy := argString(args, "groupBy")
	if groupBy == "" {
		groupBy = "aircraft"
	}
	cepQuery := map[string]string{"groupBy": groupBy}
	for key, value := range base {
		cepQuery[key] = value
	}
	overview, err := s.getJSON(ctx, "/api/range/overview", base)
	if err != nil {
		return nil, err
	}
	cep, err := s.getJSON(ctx, "/api/range/cep", cepQuery)
	if err != nil {
		return nil, err
	}
	bias, err := s.getJSON(ctx, "/api/range/bias", base)
	if err != nil {
		return nil, err
	}
	combined := map[string]json.RawMessage{
		"overview": overview,
		"cep":      cep,
		"bias":     bias,
	}
	return json.Marshal(combined)
}

// argString converts a JSON argument to its wire form. Numbers that are whole
// are printed without a decimal part, which keeps the query string tidy.
func argString(args map[string]any, key string) string {
	value, ok := args[key]
	if !ok || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		if v == math.Trunc(v) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return fmt.Sprint(v)
	}
}
