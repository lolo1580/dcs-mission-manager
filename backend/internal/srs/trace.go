package srs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dcsmanager/internal/model"
)

// Trace reports one synchronous announcement, stage by stage. It is used by the
// Auto-test endpoint and never by the normal radio queue.
type Trace struct {
	Text         string `json:"text"`
	TTS          string `json:"tts,omitempty"`
	Voice        string `json:"voice,omitempty"`
	AudioBytes   int    `json:"audioBytes,omitempty"`
	AudioMime    string `json:"audioMime,omitempty"`
	TTSLatencyMs int64  `json:"ttsLatencyMs"`
	SRSLatencyMs int64  `json:"srsLatencyMs"`
	SRSDetail    string `json:"srsDetail,omitempty"`
	Skipped      bool   `json:"skipped,omitempty"`
	TTSError     string `json:"ttsError,omitempty"`
	SRSError     string `json:"srsError,omitempty"`
	Error        string `json:"error,omitempty"`

	Audio []byte `json:"-"`
}

// SpeakSync runs the text -> TTS -> SRS chain once, without the queue, and
// returns the generated audio so the UI can play it locally. bypassSrs skips
// DCS-SR-ExternalAudio.exe but still produces and returns the audio.
func (a *Announcer) SpeakSync(ctx context.Context, session model.RangeSession, pass model.RangePass, bypassSrs bool) Trace {
	if a == nil {
		return Trace{Error: "SRS announcer is not configured"}
	}
	radioMu.Lock()
	defer radioMu.Unlock()
	trace := Trace{TTS: a.cfg.TTS, Voice: a.cfg.TTSVoice}
	text := Phrase(Announcement{Session: session, Pass: pass}, a.cfg.Lang)
	trace.Text = text
	if a.cfg.TTS == "off" {
		trace.TTSError = "TTS is disabled"
		trace.Error = trace.TTSError
		return trace
	}

	start := time.Now()
	var path string
	var err error
	switch a.cfg.TTS {
	case "http":
		path, err = a.synthesize(ctx, text)
	case "external":
		path, err = a.renderExternal(ctx, text)
	case "native":
		// A Linux backend has no Windows SAPI; the agent will speak the text
		// with its local Windows voice.
		if a.cfg.AgentURL == "" {
			path, err = a.synthesizeNative(ctx, text)
		}
	default:
		err = errors.New("unknown TTS mode: " + a.cfg.TTS)
	}
	trace.TTSLatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		trace.TTSError = err.Error()
		trace.Error = trace.TTSError
		return trace
	}
	if path != "" {
		defer os.Remove(path)
		if data, readErr := os.ReadFile(path); readErr == nil {
			trace.Audio = data
			trace.AudioBytes = len(data)
			trace.AudioMime = audioMime(path)
		} else {
			trace.TTSError = readErr.Error()
			trace.Error = trace.TTSError
			return trace
		}
	}

	if bypassSrs {
		trace.Skipped = true
		trace.SRSDetail = "SRS bypassed (local playback only)"
		return trace
	}
	if !a.cfg.Enabled {
		trace.Skipped = true
		trace.SRSDetail = "SRS announcements are disabled"
		return trace
	}
	ann := &Announcement{Session: session, Pass: pass}
	start = time.Now()
	err = a.play(ctx, ann, text, path)
	trace.SRSLatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		trace.SRSError = err.Error()
		trace.Error = trace.SRSError
		return trace
	}
	trace.SRSDetail = "sent to SRS"
	return trace
}

func audioMime(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3":
		return "audio/mpeg"
	case ".ogg":
		return "audio/ogg"
	default:
		return "audio/wav"
	}
}
