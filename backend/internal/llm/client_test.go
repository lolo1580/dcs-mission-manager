package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCommentReturnsTextAndUsage(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model != "nemotron-mini:4b" || len(body.Messages) != 2 {
			t.Errorf("request = %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"model": "nemotron-mini:4b",
			"choices": [{"message": {"content": "Impact trop long, réduis la distance de largage."}}],
			"usage": {"prompt_tokens": 42, "completion_tokens": 11, "total_tokens": 53}
		}`))
	}))
	defer srv.Close()

	client := New(Config{
		BaseURL: srv.URL + "/v1",
		Token:   "secret",
		Model:   "nemotron-mini:4b",
		Timeout: 2 * time.Second,
	})
	res, err := client.Comment(context.Background(), "system", "user")
	if err != nil {
		t.Fatalf("comment: %v", err)
	}
	if res.Text != "Impact trop long, réduis la distance de largage." {
		t.Fatalf("text = %q", res.Text)
	}
	if res.PromptTokens != 42 || res.CompletionTokens != 11 || res.TotalTokens != 53 {
		t.Fatalf("usage = %+v", res)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth = %q", gotAuth)
	}
}

func TestCommentReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "gateway down", http.StatusBadGateway)
	}))
	defer srv.Close()
	client := New(Config{BaseURL: srv.URL, Timeout: time.Second})
	if _, err := client.Comment(context.Background(), "system", "user"); err == nil {
		t.Fatal("expected an error")
	}
}
