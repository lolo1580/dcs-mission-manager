package tts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestSynthesizeWritesAudio(t *testing.T) {
	audio := []byte("RIFF....WAVEfmt ")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var body struct {
			Model  string `json:"model"`
			Input  string `json:"input"`
			Voice  string `json:"voice"`
			Format string `json:"response_format"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model != "kokoro" || body.Voice != "ff_siwis" || body.Format != "wav" {
			t.Errorf("body = %+v", body)
		}
		if body.Input != "Colt 1-1, impact 96 mètres." {
			t.Errorf("input = %q", body.Input)
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(audio)
	}))
	defer srv.Close()

	client := New(Config{
		URL:     srv.URL + "/v1",
		Model:   "kokoro",
		Voice:   "ff_siwis",
		Format:  "wav",
		Timeout: 2 * time.Second,
	})
	path, err := client.Synthesize(context.Background(), "Colt 1-1, impact 96 mètres.")
	if err != nil {
		t.Fatalf("synthesize: %v", err)
	}
	defer os.Remove(path)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(audio) {
		t.Fatalf("audio = %q", got)
	}
}

func TestVoiceForLang(t *testing.T) {
	cases := map[string]string{
		"fr-FR": "ff_siwis",
		"en-US": "am_adam",
		"en-GB": "bm_george",
		"es-ES": "ef_dora",
		"it-IT": "if_sara",
		"pt-BR": "pf_dora",
		"ja-JP": "jf_alpha",
		"zh-CN": "zf_xiaoxiao",
		"hi-IN": "hf_alpha",
	}
	for lang, want := range cases {
		if got := VoiceForLang(lang); got != want {
			t.Fatalf("VoiceForLang(%q) = %q, want %q", lang, got, want)
		}
	}
}

func TestSynthesizeReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no model", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	client := New(Config{URL: srv.URL, Timeout: time.Second})
	if _, err := client.Synthesize(context.Background(), "test"); err == nil {
		t.Fatal("expected an error")
	}
}
