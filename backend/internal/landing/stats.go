package landing

import (
	"math"
	"sort"

	"dcsmanager/internal/model"
)

// Overview is the landing dashboard summary.
type Overview struct {
	Landings        int            `json:"landings"`
	AverageScore    float64        `json:"averageScore"`
	BestScore       int            `json:"bestScore"`
	WorstScore      int            `json:"worstScore"`
	AverageSinkFpm  float64        `json:"averageSinkFpm"`
	AverageRollDeg  float64        `json:"averageRollDeg"`
	Grades          map[string]int `json:"grades"`
	AverageSpeedMps float64        `json:"averageSpeedMps,omitempty"`
}

func Summarize(items []model.Landing) Overview {
	out := Overview{Grades: map[string]int{}}
	if len(items) == 0 {
		return out
	}
	out.Landings = len(items)
	var scoreSum, sinkSum, rollSum, speedSum float64
	scores := make([]int, 0, len(items))
	for _, l := range items {
		scoreSum += float64(l.Score)
		sinkSum += l.SinkFpm
		rollSum += math.Abs(l.RollDeg)
		speedSum += l.SpeedMps
		scores = append(scores, l.Score)
		out.Grades[l.Grade]++
	}
	out.AverageScore = round1(scoreSum / float64(len(items)))
	out.AverageSinkFpm = round1(sinkSum / float64(len(items)))
	out.AverageRollDeg = round1(rollSum / float64(len(items)))
	out.AverageSpeedMps = round1(speedSum / float64(len(items)))
	sort.Ints(scores)
	out.WorstScore = scores[0]
	out.BestScore = scores[len(scores)-1]
	return out
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
