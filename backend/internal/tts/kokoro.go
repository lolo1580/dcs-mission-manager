// Package tts calls an OpenAI-compatible speech endpoint (Kokoro-FastAPI).
//
// The generated audio is written to a temporary WAV/MP3 file, which is then
// passed to DCS-SR-ExternalAudio.exe with -i. The caller owns the file and must
// remove it.
package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Config configures the Kokoro endpoint.
type Config struct {
	URL     string
	Token   string
	Model   string
	Voice   string
	Format  string
	Speed   float64
	Timeout time.Duration
}

// Client talks to /v1/audio/speech.
type Client struct {
	cfg  Config
	http *http.Client
}

// New creates a client.
func New(cfg Config) *Client {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.Model == "" {
		cfg.Model = "kokoro"
	}
	if cfg.Format == "" {
		cfg.Format = "wav"
	}
	if cfg.Speed == 0 {
		cfg.Speed = 1
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// Enabled reports whether a speech URL is configured.
func (c *Client) Enabled() bool { return c != nil && strings.TrimSpace(c.cfg.URL) != "" }

// VoiceForLang returns the English Kokoro default used by DCS Manager. The
// announcements are English-only: US English uses am_adam, British English
// uses bm_george. Other language codes fall back to the US voice so a stale
// setting can never select an unavailable non-English voice.
func VoiceForLang(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if strings.HasPrefix(lang, "en-gb") || strings.HasPrefix(lang, "en_gb") {
		return "bm_george"
	}
	return "am_adam"
}

// Synthesize renders text to a temporary audio file and returns its path.
func (c *Client) Synthesize(ctx context.Context, text string) (string, error) {
	if !c.Enabled() {
		return "", errors.New("TTS endpoint is not configured")
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("empty TTS input")
	}
	url := strings.TrimRight(c.cfg.URL, "/")
	if !strings.HasSuffix(url, "/audio/speech") {
		url += "/audio/speech"
	}
	voice := c.cfg.Voice
	if voice == "" {
		voice = VoiceForLang("fr")
	}
	body, err := json.Marshal(map[string]any{
		"model":           c.cfg.Model,
		"input":           text,
		"voice":           voice,
		"response_format": c.cfg.Format,
		"speed":           c.cfg.Speed,
	})
	if err != nil {
		return "", err
	}

	reqCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "audio/*")
	if c.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("TTS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		return "", fmt.Errorf("TTS: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	ext := "." + strings.ToLower(strings.TrimPrefix(c.cfg.Format, "."))
	path := filepath.Join(os.TempDir(), fmt.Sprintf("dcsmanager-announce-%d%s", time.Now().UnixNano(), ext))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	n, copyErr := io.Copy(file, io.LimitReader(resp.Body, 16<<20))
	closeErr := file.Close()
	if copyErr != nil {
		_ = os.Remove(path)
		return "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return "", closeErr
	}
	if n == 0 {
		_ = os.Remove(path)
		return "", errors.New("TTS returned an empty audio file")
	}
	return path, nil
}
