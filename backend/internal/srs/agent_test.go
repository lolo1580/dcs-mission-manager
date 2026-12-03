package srs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dcsmanager/internal/model"
)

func TestSendAgentCarriesAudioAndCoordinates(t *testing.T) {
	var got AgentRequest
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/announce" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	audio := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(audio, []byte("RIFFdata"), 0o600); err != nil {
		t.Fatal(err)
	}
	lat, lng := 42.3, 41.7
	a := New(Config{
		Enabled:    true,
		AgentURL:   srv.URL,
		AgentToken: "agent-secret",
		Timeout:    2 * time.Second,
	})
	err := a.sendAgent(context.Background(), &Announcement{Pass: model.RangePass{
		ImpactLat: &lat, ImpactLng: &lng,
	}}, "impact 96 mètres", audio)
	if err != nil {
		t.Fatalf("sendAgent: %v", err)
	}
	if gotAuth != "Bearer agent-secret" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if got.Text != "impact 96 mètres" || got.ImpactLat == nil || *got.ImpactLat != lat {
		t.Fatalf("request = %+v", got)
	}
	raw, err := base64.StdEncoding.DecodeString(got.Audio)
	if err != nil || string(raw) != "RIFFdata" {
		t.Fatalf("audio = %q, %v", raw, err)
	}
}

func TestSendAgentRejectsErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"ok":false,"error":"exe missing"}`))
	}))
	defer srv.Close()
	a := New(Config{Enabled: true, AgentURL: srv.URL, Timeout: time.Second})
	if err := a.sendAgent(context.Background(), nil, "test", ""); err == nil {
		t.Fatal("expected an error")
	}
}
