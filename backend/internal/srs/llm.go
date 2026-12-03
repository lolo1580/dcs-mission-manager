package srs

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// rephrase optionally improves the deterministic phrase with a short
// OpenAI-compatible completion. Any failure returns the original text: the
// radio must never go silent because a language model is slow or unavailable.
func (a *Announcer) rephrase(ctx context.Context, text string) string {
	url := strings.TrimRight(a.cfg.LLMURL, "/")
	if url == "" {
		return text
	}
	if !strings.HasSuffix(url, "/chat/completions") {
		url += "/chat/completions"
	}
	model := a.cfg.LLMModel
	if model == "" {
		model = "gpt-4o-mini"
	}
	system := "Tu es un instructeur de tir militaire. Reformule ce message radio en une seule phrase concise, sans guillemets, en conservant tous les chiffres. Maximum 120 caractères."
	if !strings.HasPrefix(strings.ToLower(a.cfg.Lang), "fr") {
		system = "You are a military gunnery instructor. Rewrite this radio call as one concise sentence, no quotes, keeping every number. Maximum 120 characters."
	}
	body, err := json.Marshal(map[string]any{
		"model":       model,
		"temperature": 0.2,
		"max_tokens":  60,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": text},
		},
	})
	if err != nil {
		return text
	}

	timeout := 3 * time.Second
	if a.cfg.Timeout > 0 && a.cfg.Timeout < timeout {
		timeout = a.cfg.Timeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return text
	}
	req.Header.Set("Content-Type", "application/json")
	if a.cfg.LLMToken != "" {
		req.Header.Set("Authorization", "Bearer "+a.cfg.LLMToken)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		a.logf("llm rephrase skipped: %v", err)
		return text
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		a.logf("llm rephrase skipped: http %d", resp.StatusCode)
		return text
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil || len(out.Choices) == 0 {
		return text
	}
	clean := cleanPhrase(out.Choices[0].Message.Content)
	if clean == "" {
		return text
	}
	return clean
}

func cleanPhrase(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimSpace(strings.Trim(s, `"'“”«»`))
	s = strings.TrimSuffix(s, ".")
	r := []rune(s)
	if len(r) > 140 {
		s = strings.TrimSpace(string(r[:140]))
	}
	if s == "" {
		return ""
	}
	return s + "."
}
