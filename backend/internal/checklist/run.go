package checklist

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"dcsmanager/internal/idgen"
)

// Pref is one account's presentation preference for a checklist: whether it is
// a favourite and where it sits in the library. A negative position means "not
// explicitly ordered", so new checklists still appear by recency.
type Pref struct {
	UID       string `json:"uid"`
	Favorite  bool   `json:"favorite"`
	Position  int    `json:"position"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`

	// Dirty and SyncRevision are internal outbox metadata, not part of the
	// document a desktop sends or receives.
	Dirty        bool  `json:"-"`
	SyncRevision int64 `json:"-"`
}

// NormalizePref trims and validates one favourite/order entry. UpdatedAt is
// assigned by the caller when it needs last-write-wins semantics.
func NormalizePref(p *Pref) error {
	p.UID = strings.TrimSpace(p.UID)
	if p.UID == "" {
		return errors.New("a preference needs a checklist uid")
	}
	if len(p.UID) > 120 {
		return errors.New("the checklist uid is too long")
	}
	if p.Position < -1 || p.Position > 100000 {
		return errors.New("invalid checklist position")
	}
	return nil
}

// Run is one execution of a checklist. It is appended when the player finishes
// a run, so the squadron can see who flew what, when, and how far they got.
// RunUID makes a push idempotent: a retried sync never creates a duplicate.
type Run struct {
	ID           int64  `json:"id,omitempty"`
	RunUID       string `json:"runUid"`
	ChecklistUID string `json:"checklistUid"`
	OwnerID      int64  `json:"ownerId,omitempty"`
	OwnerName    string `json:"owner,omitempty"`
	Aircraft     string `json:"aircraft,omitempty"`
	Checked      int    `json:"checked"`
	Total        int    `json:"total"`
	Completed    bool   `json:"completed"`
	StartedAt    int64  `json:"startedAt"`
	FinishedAt   int64  `json:"finishedAt"`
	Device       string `json:"device,omitempty"`
	DeletedAt    int64  `json:"deletedAt,omitempty"`
	SyncRevision int64  `json:"syncRevision,omitempty"`
}

// NormalizeRun trims and validates a run in place, assigning a random run uid
// when a client did not send one. Times are clamped to a coherent interval so a
// clock change cannot make a run end before it started.
func NormalizeRun(r *Run) error {
	r.RunUID = strings.TrimSpace(r.RunUID)
	r.ChecklistUID = strings.TrimSpace(r.ChecklistUID)
	r.Aircraft = strings.TrimSpace(r.Aircraft)
	r.Device = strings.TrimSpace(r.Device)
	r.OwnerName = strings.TrimSpace(r.OwnerName)

	if r.ChecklistUID == "" {
		return errors.New("a run needs a checklist uid")
	}
	if len(r.ChecklistUID) > 120 {
		return errors.New("the checklist uid is too long")
	}
	if r.RunUID == "" {
		r.RunUID = idgen.New("run_")
	}
	if len(r.RunUID) > 120 {
		return errors.New("the run uid is too long")
	}
	if len(r.Aircraft) > 64 {
		return errors.New("the aircraft name is too long (64 characters maximum)")
	}
	if len(r.Device) > 80 {
		return errors.New("the device name is too long (80 characters maximum)")
	}
	if len(r.OwnerName) > 80 {
		return errors.New("the owner name is too long (80 characters maximum)")
	}
	if r.Total < 1 {
		return errors.New("a run needs at least one item")
	}
	if r.Total > 10000 || r.Checked > 10000 {
		return fmt.Errorf("a run cannot have more than 10000 items")
	}
	if r.Checked < 0 {
		r.Checked = 0
	}
	if r.Checked > r.Total {
		return errors.New("checked items cannot exceed the total")
	}

	now := time.Now().UnixMilli()
	if r.StartedAt <= 0 {
		r.StartedAt = now
	}
	if r.FinishedAt <= 0 {
		r.FinishedAt = now
	}
	if r.FinishedAt < r.StartedAt {
		r.FinishedAt = r.StartedAt
	}
	return nil
}
