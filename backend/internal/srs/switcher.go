package srs

import (
	"context"
	"sync"

	"dcsmanager/internal/model"
)

// Switcher owns the current Announcer and can replace it at runtime when the
// Settings tab saves a new radio configuration. It is the stable value wired
// into the API and the training listener; callers never see a stopped worker.
type Switcher struct {
	ctx context.Context

	mu      sync.RWMutex
	current *Announcer
	cancel  context.CancelFunc
}

// NewSwitcher creates an empty switcher. Call Configure before announcing.
func NewSwitcher(ctx context.Context) *Switcher {
	if ctx == nil {
		ctx = context.Background()
	}
	return &Switcher{ctx: ctx}
}

// Configure stops the previous worker and starts a new one. It returns the new
// status so the caller can answer the settings request immediately.
func (s *Switcher) Configure(cfg Config) Status {
	child, cancel := context.WithCancel(s.ctx)
	next := New(cfg)

	s.mu.Lock()
	previousCancel := s.cancel
	s.current = next
	s.cancel = cancel
	s.mu.Unlock()

	if previousCancel != nil {
		previousCancel()
	}
	go next.Run(child)
	return next.Status()
}

// Announce forwards to the current announcer.
func (s *Switcher) Announce(session model.RangeSession, pass model.RangePass) {
	s.mu.RLock()
	current := s.current
	s.mu.RUnlock()
	if current != nil {
		current.Announce(session, pass)
	}
}

// SpeakSync runs one announcement synchronously through the current worker,
// for the Auto-test endpoint. It bypasses the queue so the caller can show each
// stage and return the generated audio.
func (s *Switcher) SpeakSync(ctx context.Context, session model.RangeSession, pass model.RangePass, bypassSrs bool) Trace {
	s.mu.RLock()
	current := s.current
	s.mu.RUnlock()
	if current == nil {
		return Trace{Error: "SRS announcer is not configured"}
	}
	return current.SpeakSync(ctx, session, pass, bypassSrs)
}

// Say forwards a free-form announcement.
func (s *Switcher) Say(text string) {
	s.mu.RLock()
	current := s.current
	s.mu.RUnlock()
	if current != nil {
		current.Say(text)
	}
}

// SayLanding forwards a touchdown announcement that respects TrainingOnly.
func (s *Switcher) SayLanding(l model.Landing) {
	s.mu.RLock()
	current := s.current
	s.mu.RUnlock()
	if current != nil {
		current.SayLanding(l)
	}
}

// Status reports the current configuration and counters.
func (s *Switcher) Status() Status {
	s.mu.RLock()
	current := s.current
	s.mu.RUnlock()
	if current == nil {
		return Status{Enabled: false}
	}
	return current.Status()
}
