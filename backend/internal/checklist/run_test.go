package checklist

import (
	"testing"
	"time"
)

func TestNormalizeRun(t *testing.T) {
	now := time.Now().UnixMilli()
	run := Run{
		ChecklistUID: " cl_1 ",
		Total:        3,
		Checked:      2,
		StartedAt:    now + 5000,
		FinishedAt:   now,
	}
	if err := NormalizeRun(&run); err != nil {
		t.Fatal(err)
	}
	if run.RunUID == "" {
		t.Fatal("a run uid should be generated")
	}
	if run.ChecklistUID != "cl_1" {
		t.Fatalf("checklist uid = %q", run.ChecklistUID)
	}
	if run.FinishedAt != run.StartedAt {
		t.Fatalf("times should be clamped: %d > %d", run.StartedAt, run.FinishedAt)
	}
}

func TestNormalizeRunRejectsInvalidTotals(t *testing.T) {
	cases := []Run{
		{Total: 0},
		{Total: 3, Checked: 4},
		{ChecklistUID: "cl_1", Total: -1},
	}
	for _, run := range cases {
		if err := NormalizeRun(&run); err == nil {
			t.Errorf("NormalizeRun(%+v) should fail", run)
		}
	}
}
