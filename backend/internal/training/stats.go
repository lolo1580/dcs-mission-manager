package training

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"dcsmanager/internal/model"
)

// Overview is the aggregate shown on the range dashboard.
type Overview struct {
	Sessions       int            `json:"sessions"`
	Passes         int            `json:"passes"`
	ScoredPasses   int            `json:"scoredPasses"` // bomb/rocket
	GunPasses      int            `json:"gunPasses"`
	InvalidPasses  int            `json:"invalidPasses"`
	GunRounds      int            `json:"gunRounds"`
	GunHits        int            `json:"gunHits"`
	GunPct         float64        `json:"gunPct"`
	CEPM           float64        `json:"cepM"` // alias of CEP50M
	CEP50M         float64        `json:"cep50M"`
	CEP90M         float64        `json:"cep90M"`
	MeanDistanceM  float64        `json:"meanDistanceM"`
	BestDistanceM  float64        `json:"bestDistanceM"`
	WorstDistanceM float64        `json:"worstDistanceM"`
	HitPct         float64        `json:"hitPct"` // passes graded good or excellent
	Grades         map[string]int `json:"grades"`
	Weapons        map[string]int `json:"weapons"`
}

// Summarize computes the dashboard aggregates from passes.
func Summarize(passes []model.RangePass) Overview {
	out := Overview{Grades: map[string]int{}, Weapons: map[string]int{}}
	var distances []float64
	good := 0
	sessions := map[int64]struct{}{}
	for _, p := range passes {
		sessions[p.SessionID] = struct{}{}
		out.Passes++
		out.Weapons[p.WeaponKind]++
		if p.Quality != "" {
			out.Grades[p.Quality]++
			if p.Quality == "good" || p.Quality == "excellent" {
				good++
			}
		}
		if p.WeaponKind == "gun" {
			out.GunPasses++
			if !p.Valid {
				out.InvalidPasses++
				continue
			}
			out.GunRounds += p.RoundsFired
			out.GunHits += p.RoundsHit
			continue
		}
		out.ScoredPasses++
		distances = append(distances, p.DistanceM)
	}
	out.Sessions = len(sessions)
	if out.GunRounds > 0 {
		out.GunPct = round1(float64(out.GunHits) / float64(out.GunRounds) * 100)
	}
	if out.Passes > 0 {
		out.HitPct = round1(float64(good) / float64(out.Passes) * 100)
	}
	if len(distances) > 0 {
		out.CEP50M = round1(Percentile(distances, 0.5))
		out.CEPM = out.CEP50M
		out.CEP90M = round1(Percentile(distances, 0.9))
		out.MeanDistanceM = round1(mean(distances))
		sort.Float64s(distances)
		out.BestDistanceM = round1(distances[0])
		out.WorstDistanceM = round1(distances[len(distances)-1])
	}
	return out
}

// Percentile returns the p-quantile (0..1) with linear interpolation.
func Percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := p * float64(len(sorted)-1)
	low := int(math.Floor(pos))
	high := int(math.Ceil(pos))
	if low == high {
		return sorted[low]
	}
	ratio := pos - float64(low)
	return sorted[low] + (sorted[high]-sorted[low])*ratio
}

// CEPGroup is one aircraft/weapon/pilot row of the CEP breakdown.
type CEPGroup struct {
	Key           string  `json:"key"`
	Passes        int     `json:"passes"`
	ScoredPasses  int     `json:"scoredPasses"`
	CEPM          float64 `json:"cepM"`
	CEP50M        float64 `json:"cep50M"`
	CEP90M        float64 `json:"cep90M"`
	MeanDistanceM float64 `json:"meanDistanceM"`
	GunPct        float64 `json:"gunPct"`
}

// GroupCEP builds a CEP breakdown. groupBy is aircraft, weapon or pilot.
func GroupCEP(passes []model.RangePass, groupBy string) []CEPGroup {
	type acc struct {
		distances []float64
		passes    int
		gunRounds int
		gunHits   int
	}
	groups := map[string]*acc{}
	for _, p := range passes {
		key := ""
		switch groupBy {
		case "weapon":
			key = p.WeaponName
			if key == "" {
				key = p.WeaponKind
			}
		case "pilot":
			key = p.Callsign
			if key == "" {
				key = p.PilotName
			}
		default:
			key = p.Aircraft
		}
		if key == "" {
			key = "—"
		}
		a := groups[key]
		if a == nil {
			a = &acc{}
			groups[key] = a
		}
		a.passes++
		if p.WeaponKind == "gun" {
			if p.Valid {
				a.gunRounds += p.RoundsFired
				a.gunHits += p.RoundsHit
			}
			continue
		}
		a.distances = append(a.distances, p.DistanceM)
	}
	out := make([]CEPGroup, 0, len(groups))
	for key, a := range groups {
		g := CEPGroup{Key: key, Passes: a.passes, ScoredPasses: len(a.distances)}
		if len(a.distances) > 0 {
			g.CEP50M = round1(Percentile(a.distances, 0.5))
			g.CEPM = g.CEP50M
			g.CEP90M = round1(Percentile(a.distances, 0.9))
			g.MeanDistanceM = round1(mean(a.distances))
		}
		if a.gunRounds > 0 {
			g.GunPct = round1(float64(a.gunHits) / float64(a.gunRounds) * 100)
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ScoredPasses != out[j].ScoredPasses {
			return out[i].ScoredPasses > out[j].ScoredPasses
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// Bias describes systematic miss patterns for bomb/rocket passes.
type Bias struct {
	Passes     int          `json:"passes"`
	MeanAlongM float64      `json:"meanAlongM"` // positive = beyond the target
	MeanCrossM float64      `json:"meanCrossM"` // positive = right of the attack heading
	LongShort  string       `json:"longShort"`  // long, short, centered
	LeftRight  string       `json:"leftRight"`  // left, right, centered
	ByDive     []BiasBucket `json:"byDive"`
	BySpeed    []BiasBucket `json:"bySpeed"`
}

type BiasBucket struct {
	Label         string  `json:"label"`
	Passes        int     `json:"passes"`
	MeanDistanceM float64 `json:"meanDistanceM"`
}

// AnalyzeBias decomposes each miss into along/cross-track using the attack
// heading, then groups distances by dive angle and release speed.
func AnalyzeBias(passes []model.RangePass) Bias {
	var out Bias
	var along, cross []float64
	diveBuckets := map[string][]float64{}
	speedBuckets := map[string][]float64{}
	for _, p := range passes {
		if p.WeaponKind == "gun" {
			continue
		}
		out.Passes++
		bearing := p.BearingDeg * math.Pi / 180
		heading := p.HeadingDeg * math.Pi / 180
		north := p.DistanceM * math.Cos(bearing)
		east := p.DistanceM * math.Sin(bearing)
		a := north*math.Cos(heading) + east*math.Sin(heading)
		c := -north*math.Sin(heading) + east*math.Cos(heading)
		along = append(along, a)
		cross = append(cross, c)

		dive := "inconnu"
		switch {
		case p.DiveAngleDeg < -30:
			dive = "> 30°"
		case p.DiveAngleDeg < -15:
			dive = "15–30°"
		case p.DiveAngleDeg < -1:
			dive = "< 15°"
		}
		diveBuckets[dive] = append(diveBuckets[dive], p.DistanceM)

		speed := "inconnu"
		switch {
		case p.IASReleaseMs > 0 && p.IASReleaseMs < 120:
			speed = "< 120 m/s"
		case p.IASReleaseMs >= 120 && p.IASReleaseMs <= 180:
			speed = "120–180 m/s"
		case p.IASReleaseMs > 180:
			speed = "> 180 m/s"
		}
		speedBuckets[speed] = append(speedBuckets[speed], p.DistanceM)
	}
	if len(along) == 0 {
		out.LongShort = "centered"
		out.LeftRight = "centered"
		return out
	}
	out.MeanAlongM = round1(mean(along))
	out.MeanCrossM = round1(mean(cross))
	switch {
	case out.MeanAlongM > 15:
		out.LongShort = "long"
	case out.MeanAlongM < -15:
		out.LongShort = "short"
	default:
		out.LongShort = "centered"
	}
	switch {
	case out.MeanCrossM > 15:
		out.LeftRight = "right"
	case out.MeanCrossM < -15:
		out.LeftRight = "left"
	default:
		out.LeftRight = "centered"
	}
	out.ByDive = buckets(diveBuckets)
	out.BySpeed = buckets(speedBuckets)
	return out
}

func buckets(source map[string][]float64) []BiasBucket {
	order := []string{"< 15°", "15–30°", "> 30°", "inconnu", "< 120 m/s", "120–180 m/s", "> 180 m/s"}
	var out []BiasBucket
	for _, label := range order {
		values := source[label]
		if len(values) == 0 {
			continue
		}
		out = append(out, BiasBucket{Label: label, Passes: len(values), MeanDistanceM: round1(mean(values))})
	}
	return out
}

// ClockHour converts a bearing to the radio "o'clock" position (1..12).
func ClockHour(bearingDeg float64) int {
	hour := int(math.Round(bearingDeg/30)) % 12
	if hour == 0 {
		hour = 12
	}
	return hour
}

// Debrief renders a deterministic instructor-style debrief in FR or EN.
func Debrief(overview Overview, bias Bias, lang string) string {
	french := !strings.HasPrefix(strings.ToLower(lang), "en")
	var b strings.Builder
	if french {
		fmt.Fprintf(&b, "Débrief campagne : %d passe(s), CEP %.0f m", overview.Passes, overview.CEPM)
		if overview.GunRounds > 0 {
			fmt.Fprintf(&b, ", canon %.0f %% (%d/%d)", overview.GunPct, overview.GunHits, overview.GunRounds)
		}
		b.WriteString(".\n")
		b.WriteString("Points forts : ")
		if overview.CEPM > 0 && overview.CEPM <= 50 {
			b.WriteString("précision au-dessus du seuil de référence. ")
		} else if overview.GunPct >= 60 {
			b.WriteString("bonne maîtrise du canon. ")
		} else {
			b.WriteString("régularité à confirmer. ")
		}
		b.WriteString("\nÀ corriger : ")
		switch bias.LongShort {
		case "long":
			fmt.Fprintf(&b, "tirs en moyenne %.0f m trop longs. ", math.Abs(bias.MeanAlongM))
		case "short":
			fmt.Fprintf(&b, "tirs en moyenne %.0f m trop courts. ", math.Abs(bias.MeanAlongM))
		default:
			b.WriteString("distance globalement centrée. ")
		}
		switch bias.LeftRight {
		case "right":
			fmt.Fprintf(&b, "dérive moyenne %.0f m à droite. ", math.Abs(bias.MeanCrossM))
		case "left":
			fmt.Fprintf(&b, "dérive moyenne %.0f m à gauche. ", math.Abs(bias.MeanCrossM))
		default:
			b.WriteString("axe latéral centré. ")
		}
		b.WriteString("\nConseils : ")
		b.WriteString("viser le point de largage avec une marge de sécurité, puis corriger d’une passe à l’autre en fonction du biais mesuré.")
	} else {
		fmt.Fprintf(&b, "Range debrief: %d pass(es), CEP %.0f m", overview.Passes, overview.CEPM)
		if overview.GunRounds > 0 {
			fmt.Fprintf(&b, ", gun %.0f%% (%d/%d)", overview.GunPct, overview.GunHits, overview.GunRounds)
		}
		b.WriteString(".\n")
		b.WriteString("Strengths: ")
		if overview.CEPM > 0 && overview.CEPM <= 50 {
			b.WriteString("accuracy above the reference threshold. ")
		} else if overview.GunPct >= 60 {
			b.WriteString("good gun control. ")
		} else {
			b.WriteString("consistency still to confirm. ")
		}
		b.WriteString("\nTo improve: ")
		switch bias.LongShort {
		case "long":
			fmt.Fprintf(&b, "shots average %.0f m long. ", math.Abs(bias.MeanAlongM))
		case "short":
			fmt.Fprintf(&b, "shots average %.0f m short. ", math.Abs(bias.MeanAlongM))
		default:
			b.WriteString("distance is broadly centered. ")
		}
		switch bias.LeftRight {
		case "right":
			fmt.Fprintf(&b, "average drift %.0f m right. ", math.Abs(bias.MeanCrossM))
		case "left":
			fmt.Fprintf(&b, "average drift %.0f m left. ", math.Abs(bias.MeanCrossM))
		default:
			b.WriteString("lateral axis is centered. ")
		}
		b.WriteString("\nAdvice: aim with a safety margin, then correct from pass to pass using the measured bias.")
	}
	return b.String()
}

func mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
