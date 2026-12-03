package srs

import (
	"context"
	"testing"

	"dcsmanager/internal/model"
)

func TestSwitcherConfigure(t *testing.T) {
	sw := NewSwitcher(context.Background())
	status := sw.Configure(Config{Enabled: false, Freq: "251.0"})
	if status.Enabled {
		t.Fatal("disabled config reported as enabled")
	}
	status = sw.Configure(Config{Enabled: true, Freq: "251.0", Coalition: 1})
	if !status.Enabled || status.Freq != "251.0" || status.Coalition != 1 {
		t.Fatalf("status = %+v", status)
	}
	if sw.Status().Freq != "251.0" {
		t.Fatalf("switcher status = %+v", sw.Status())
	}
	// Announce must be a no-op with a disabled worker, not a panic.
	sw.Configure(Config{Enabled: false})
	sw.Announce(model.RangeSession{}, samplePass())
}
