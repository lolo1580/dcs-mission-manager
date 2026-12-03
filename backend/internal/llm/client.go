// Package llm is a minimal OpenAI-compatible client for LiteLLM.
//
// It asks for one short instructor sentence and returns the text together with
// the token usage reported by the gateway. Any transport or parsing error is
// returned to the caller, which falls back to the deterministic phrase.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Config configures the LiteLLM endpoint.
type Config struct {
	BaseURL   string
	Token     string
	Model     string
	Timeout   time.Duration
	MaxTokens int
}

// Result is one completion with its accounting.
type Result struct {
	Text             string
	Model            string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Latency          time.Duration
}

// Client talks to an OpenAI-compatible /chat/completions endpoint.
type Client struct {
	cfg  Config
	http *http.Client
}

// New creates a client. An empty BaseURL makes Comment return an error.
func New(cfg Config) *Client {
	// A cold 4B model can take ~12 seconds to load into VRAM on a small GPU;
	// 25 seconds leaves headroom without hanging the UI indefinitely.
	if cfg.Timeout < 25*time.Second {
		cfg.Timeout = 25 * time.Second
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 60
	}
	if cfg.Model == "" {
		cfg.Model = "nemotron-mini:4b"
	}
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// Enabled reports whether a base URL was configured.
func (c *Client) Enabled() bool { return c != nil && strings.TrimSpace(c.cfg.BaseURL) != "" }

// Comment asks the model for one sentence. system and user are provided by the
// caller so the prompt language can follow the UI.
func (c *Client) Comment(ctx context.Context, system, user string) (Result, error) {
	if !c.Enabled() {
		return Result{}, errors.New("LLM endpoint is not configured")
	}
	url := strings.TrimRight(c.cfg.BaseURL, "/")
	if !strings.HasSuffix(url, "/chat/completions") {
		url += "/chat/completions"
	}
	body, err := json.Marshal(map[string]any{
		"model":       c.cfg.Model,
		"temperature": 0.2,
		"max_tokens":  c.cfg.MaxTokens,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	})
	if err != nil {
		return Result{}, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}

	start := time.Now()
	resp, err := c.http.Do(req)
	latency := time.Since(start)
	if err != nil {
		return Result{Latency: latency}, fmt.Errorf("LiteLLM: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return Result{Latency: latency}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{Latency: latency}, fmt.Errorf("LiteLLM: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Result{Latency: latency}, fmt.Errorf("LiteLLM decode: %w", err)
	}
	if len(out.Choices) == 0 {
		return Result{Latency: latency}, errors.New("LiteLLM returned no choice")
	}
	text := clean(out.Choices[0].Message.Content)
	if text == "" {
		return Result{Latency: latency}, errors.New("LiteLLM returned an empty sentence")
	}
	model := out.Model
	if model == "" {
		model = c.cfg.Model
	}
	return Result{
		Text:             text,
		Model:            model,
		PromptTokens:     out.Usage.PromptTokens,
		CompletionTokens: out.Usage.CompletionTokens,
		TotalTokens:      out.Usage.TotalTokens,
		Latency:          latency,
	}, nil
}

func clean(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimSpace(strings.Trim(s, `"'“”«»`))
	s = strings.TrimSuffix(s, ".")
	runes := []rune(s)
	if len(runes) > 180 {
		s = strings.TrimSpace(string(runes[:180]))
	}
	if s == "" {
		return ""
	}
	return s + "."
}
