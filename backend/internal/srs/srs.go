package srs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dcsmanager/internal/model"
	"dcsmanager/internal/tts"
)

// Config is the radio announcer configuration.
type Config struct {
	Enabled bool

	ExePath    string
	Freq       string
	Modulation string
	Coalition  int // 0 spectator, 1 red, 2 blue
	Port       int
	Name       string
	Volume     float64 // 0..1
	Speed      float64
	Lang       string
	Gender     string
	Voice      string

	TTS        string // native, external, http, off
	TTSCommand string // shell template with {text} and {out}
	TTSURL     string // Kokoro-compatible /v1/audio/speech
	TTSToken   string
	TTSModel   string
	TTSVoice   string
	TTSFormat  string
	TTSTimeout time.Duration

	LLMURL   string
	LLMToken string
	LLMModel string

	// AgentURL, when set, sends each announcement to a Windows SRS agent
	// instead of running DCS-SR-ExternalAudio.exe locally.
	AgentURL   string
	AgentToken string

	Coalesce         string // off, latest, aggregate
	MinGap           time.Duration
	AggregateWindow  time.Duration
	Timeout          time.Duration
	TransmitAtTarget bool
	Announce         string // all, scored, poor
	// TrainingOnly mutes range and landing calls outside a mission flagged as
	// training (DCSM_TRAINING or the DCS-side mission name list).
	TrainingOnly bool
}

// withDefaults fills every zero value with the documented default.
func (c Config) withDefaults() Config {
	if c.Freq == "" {
		c.Freq = "251.0"
	}
	if c.Modulation == "" {
		c.Modulation = "AM"
	}
	if c.Port == 0 {
		c.Port = 5002
	}
	if c.Name == "" {
		c.Name = "DCS Manager Range"
	}
	if c.Volume <= 0 || c.Volume > 1 {
		c.Volume = 1
	}
	if c.Speed == 0 {
		c.Speed = 1
	}
	if c.Lang == "" {
		c.Lang = "en-US"
	}
	if c.TTS == "" {
		c.TTS = "native"
	}
	if c.TTSFormat == "" {
		c.TTSFormat = "wav"
	}
	if c.TTSTimeout <= 0 {
		c.TTSTimeout = 10 * time.Second
	}
	if c.TTSVoice == "" {
		c.TTSVoice = tts.VoiceForLang(c.Lang)
	}
	if c.Coalesce == "" {
		c.Coalesce = "aggregate"
	}
	if c.MinGap <= 0 {
		c.MinGap = 4 * time.Second
	}
	if c.AggregateWindow <= 0 {
		c.AggregateWindow = 2 * time.Second
	}
	if c.Timeout <= 0 {
		c.Timeout = 30 * time.Second
	}
	if c.Announce == "" {
		c.Announce = "all"
	}
	if c.ExePath == "" {
		c.ExePath = DetectExe()
	}
	c.ExePath = strings.Trim(strings.TrimSpace(c.ExePath), `"`)
	c.AgentURL = strings.TrimRight(strings.TrimSpace(c.AgentURL), "/")
	c.TTSURL = strings.TrimSpace(c.TTSURL)
	c.LLMURL = strings.TrimSpace(c.LLMURL)
	return c
}

func (c Config) wants(p model.RangePass) bool {
	switch c.Announce {
	case "scored":
		return p.Quality != "" && p.Quality != "miss"
	case "poor":
		return p.Quality == "poor" || p.Quality == "miss"
	default:
		return true
	}
}

// Status is the read-only picture shown in the settings panel.
type Status struct {
	Enabled      bool   `json:"enabled"`
	TTS          string `json:"tts"`
	Voice        string `json:"voice,omitempty"`
	Agent        string `json:"agent,omitempty"`
	Exe          string `json:"exe,omitempty"`
	ExeFound     bool   `json:"exeFound"`
	Freq         string `json:"freq"`
	Modulation   string `json:"modulation"`
	Coalition    int    `json:"coalition"`
	Name         string `json:"name"`
	Coalesce     string `json:"coalesce"`
	QueueDepth   int    `json:"queueDepth"`
	Queued       uint64 `json:"queued"`
	Spoken       uint64 `json:"spoken"`
	Dropped      uint64 `json:"dropped"`
	Failed       uint64 `json:"failed"`
	LastText     string `json:"lastText,omitempty"`
	LastSpokenAt int64  `json:"lastSpokenAt,omitempty"`
	LastError    string `json:"lastError,omitempty"`
}

type job struct {
	ann  *Announcement
	text string
}

// Announcer serialises every call to DCS-SR-ExternalAudio.exe. A single worker
// owns the process, so two announcements can never overlap; callers enqueue and
// return immediately.
type Announcer struct {
	cfg    Config
	logger *log.Logger
	queue  chan job

	queued  atomic.Uint64
	dropped atomic.Uint64
	spoken  atomic.Uint64
	failed  atomic.Uint64

	lastSpokenAt atomic.Int64

	mu        sync.Mutex
	lastText  string
	lastError string

	// lastByKey is only touched by the worker goroutine.
	lastByKey map[string]time.Time
}

// New creates an announcer. It does not start the worker; call Run.
func New(cfg Config) *Announcer {
	cfg = cfg.withDefaults()
	return &Announcer{
		cfg:       cfg,
		logger:    log.Default(),
		queue:     make(chan job, 64),
		lastByKey: map[string]time.Time{},
	}
}

// Announce enqueues one pass. It never blocks: a full queue drops the
// announcement and increments the dropped counter.
func (a *Announcer) Announce(session model.RangeSession, pass model.RangePass) {
	if a == nil || !a.cfg.Enabled {
		return
	}
	if a.cfg.TrainingOnly && !session.Training {
		return
	}
	if !a.cfg.wants(pass) {
		return
	}
	a.enqueue(job{ann: &Announcement{Session: session, Pass: pass}})
}

// Say enqueues a free-form announcement (used by the settings test button).
func (a *Announcer) Say(text string) {
	if a == nil || !a.cfg.Enabled {
		return
	}
	if strings.TrimSpace(text) == "" {
		text = "DCS Manager, test radio, five by five."
	}
	a.enqueue(job{text: text})
}

// SayLanding enqueues the touchdown call, using the announcer's current
// language and respecting the TrainingOnly setting.
func (a *Announcer) SayLanding(l model.Landing) {
	if a == nil || !a.cfg.Enabled {
		return
	}
	if a.cfg.TrainingOnly && !l.Training {
		return
	}
	a.Say(LandingPhrase(l, a.cfg.Lang))
}

func (a *Announcer) enqueue(j job) {
	select {
	case a.queue <- j:
		a.queued.Add(1)
	default:
		a.dropped.Add(1)
	}
}

// Run owns the worker until ctx is cancelled.
func (a *Announcer) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case first := <-a.queue:
			if first.text != "" {
				a.speak(ctx, first.text, nil)
				continue
			}
			batch := []Announcement{*first.ann}
			if a.cfg.Coalesce != "off" {
				timer := time.NewTimer(a.cfg.AggregateWindow)
			collect:
				for {
					select {
					case <-ctx.Done():
						timer.Stop()
						return
					case next := <-a.queue:
						if next.text != "" {
							a.speak(ctx, next.text, nil)
							continue
						}
						batch = append(batch, *next.ann)
					case <-timer.C:
						timer.Stop()
						break collect
					}
				}
			}
			a.handleBatch(ctx, batch)
		}
	}
}

func (a *Announcer) handleBatch(ctx context.Context, batch []Announcement) {
	if len(batch) == 0 {
		return
	}
	if a.cfg.Coalesce == "latest" {
		batch = latestPerCallsign(batch)
	}
	for _, group := range groupByCallsign(batch) {
		if ctx.Err() != nil {
			return
		}
		text := Phrase(group[len(group)-1], a.cfg.Lang)
		if a.cfg.Coalesce == "aggregate" && len(group) > 1 {
			text = AggregatePhrase(group, a.cfg.Lang)
		}
		key := Callsign(group[len(group)-1])
		if !a.waitGap(ctx, key) {
			return
		}
		ann := group[len(group)-1]
		a.speak(ctx, text, &ann)
		a.lastByKey[key] = time.Now()
	}
}

func (a *Announcer) waitGap(ctx context.Context, key string) bool {
	last := a.lastByKey[key]
	if last.IsZero() {
		return true
	}
	wait := a.cfg.MinGap - time.Since(last)
	if wait <= 0 {
		return true
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// radioMu serialises every TTS/SRS call across announcer instances. It matters
// when Settings replaces the announcer: the old and new workers must never
// speak over each other during the hand-over.
var radioMu sync.Mutex

func (a *Announcer) speak(ctx context.Context, text string, ann *Announcement) {
	radioMu.Lock()
	defer radioMu.Unlock()
	if a.cfg.TTS == "off" || strings.TrimSpace(text) == "" {
		return
	}
	// Do not rephrase twice: the training pipeline already produced the AI
	// sentence and stored it on the pass. The SRS-only rephrase remains for
	// free-form test announcements and passes without an AI comment.
	if a.cfg.LLMURL != "" && (ann == nil || strings.TrimSpace(ann.Pass.AIComment) == "") {
		text = a.rephrase(ctx, text)
	}
	a.setText(text)

	var err error
	switch a.cfg.TTS {
	case "http":
		var audio string
		audio, err = a.synthesize(ctx, text)
		if err == nil {
			defer os.Remove(audio)
			err = a.play(ctx, ann, text, audio)
		} else {
			a.logf("Kokoro TTS failed, falling back to deterministic voice: %v", err)
			err = a.play(ctx, ann, text, "")
		}
	case "external":
		if strings.TrimSpace(a.cfg.TTSCommand) != "" {
			var audio string
			audio, err = a.renderExternal(ctx, text)
			if err == nil {
				defer os.Remove(audio)
				err = a.play(ctx, ann, text, audio)
			} else {
				a.logf("external TTS failed, falling back to native: %v", err)
				err = a.play(ctx, ann, text, "")
			}
		} else {
			err = a.play(ctx, ann, text, "")
		}
	default:
		err = a.play(ctx, ann, text, "")
	}

	if err != nil {
		a.failed.Add(1)
		a.setError(err)
		a.logf("announcement failed: %v", err)
		return
	}
	a.spoken.Add(1)
	a.lastSpokenAt.Store(time.Now().UnixMilli())
}

func (a *Announcer) synthesize(ctx context.Context, text string) (string, error) {
	return tts.New(tts.Config{
		URL:     a.cfg.TTSURL,
		Token:   a.cfg.TTSToken,
		Model:   a.cfg.TTSModel,
		Voice:   a.cfg.TTSVoice,
		Format:  a.cfg.TTSFormat,
		Speed:   a.cfg.Speed,
		Timeout: a.cfg.TTSTimeout,
	}).Synthesize(ctx, text)
}

// play sends the announcement to the local executable or to a Windows agent.
func (a *Announcer) play(ctx context.Context, ann *Announcement, text, audio string) error {
	if a.cfg.AgentURL != "" {
		return a.sendAgent(ctx, ann, text, audio)
	}
	return a.runExe(ctx, a.cfg.commandArgs(ann, text, audio))
}

func (a *Announcer) runExe(ctx context.Context, args []string) error {
	exe := strings.Trim(strings.TrimSpace(a.cfg.ExePath), `"`)
	if exe == "" {
		return errors.New("DCS-SR-ExternalAudio.exe not found")
	}
	if _, err := os.Stat(exe); err != nil {
		return fmt.Errorf("DCS-SR-ExternalAudio.exe: %w", err)
	}
	runCtx, cancel := context.WithTimeout(ctx, a.cfg.Timeout)
	defer cancel()
	return runCommand(runCtx, exe, args)
}

func (a *Announcer) renderExternal(ctx context.Context, text string) (string, error) {
	out := filepath.Join(os.TempDir(), fmt.Sprintf("dcsmanager-announce-%d.wav", time.Now().UnixNano()))
	// Do not interpolate the announcement text into the shell command. Pass it
	// through the environment and reference it from the template instead; a
	// callsign or LLM comment must never become command syntax.
	textRef, outRef := `%DCSM_TTS_TEXT%`, `%DCSM_TTS_OUT%`
	if runtime.GOOS != "windows" {
		textRef, outRef = `"$DCSM_TTS_TEXT"`, `"$DCSM_TTS_OUT"`
	}
	cmdline := strings.ReplaceAll(a.cfg.TTSCommand, "{text}", textRef)
	cmdline = strings.ReplaceAll(cmdline, "{out}", outRef)
	runCtx, cancel := context.WithTimeout(ctx, a.cfg.Timeout)
	defer cancel()
	if err := runShell(runCtx, cmdline, []string{
		"DCSM_TTS_TEXT=" + text,
		"DCSM_TTS_OUT=" + out,
	}); err != nil {
		return "", err
	}
	if _, err := os.Stat(out); err != nil {
		return "", fmt.Errorf("external TTS produced no file: %w", err)
	}
	return out, nil
}

// Status returns the current counters and configuration summary.
func (a *Announcer) Status() Status {
	if a == nil {
		return Status{Enabled: false}
	}
	a.mu.Lock()
	lastText, lastErr := a.lastText, a.lastError
	a.mu.Unlock()
	// In agent mode the executable lives on the Windows PC, not on this host.
	exeFound := a.cfg.AgentURL != ""
	if !exeFound && a.cfg.ExePath != "" {
		if _, err := os.Stat(a.cfg.ExePath); err == nil {
			exeFound = true
		}
	}
	return Status{
		Enabled:      a.cfg.Enabled,
		TTS:          a.cfg.TTS,
		Voice:        a.cfg.TTSVoice,
		Agent:        a.cfg.AgentURL,
		Exe:          a.cfg.ExePath,
		ExeFound:     exeFound,
		Freq:         a.cfg.Freq,
		Modulation:   a.cfg.Modulation,
		Coalition:    a.cfg.Coalition,
		Name:         a.cfg.Name,
		Coalesce:     a.cfg.Coalesce,
		QueueDepth:   len(a.queue),
		Queued:       a.queued.Load(),
		Spoken:       a.spoken.Load(),
		Dropped:      a.dropped.Load(),
		Failed:       a.failed.Load(),
		LastText:     lastText,
		LastSpokenAt: a.lastSpokenAt.Load(),
		LastError:    lastErr,
	}
}

func (a *Announcer) setText(text string) {
	a.mu.Lock()
	a.lastText = text
	a.mu.Unlock()
}

func (a *Announcer) setError(err error) {
	if err == nil {
		return
	}
	a.mu.Lock()
	a.lastError = err.Error()
	a.mu.Unlock()
}

func (a *Announcer) logf(format string, args ...any) {
	if a.logger != nil {
		a.logger.Printf("srs: "+format, args...)
	}
}

func latestPerCallsign(batch []Announcement) []Announcement {
	index := map[string]int{}
	var out []Announcement
	for _, ann := range batch {
		key := Callsign(ann)
		if i, ok := index[key]; ok {
			out[i] = ann
			continue
		}
		index[key] = len(out)
		out = append(out, ann)
	}
	return out
}

func groupByCallsign(batch []Announcement) [][]Announcement {
	index := map[string]int{}
	var out [][]Announcement
	for _, ann := range batch {
		key := Callsign(ann)
		if i, ok := index[key]; ok {
			out[i] = append(out[i], ann)
			continue
		}
		index[key] = len(out)
		out = append(out, []Announcement{ann})
	}
	return out
}
