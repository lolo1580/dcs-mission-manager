package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dcsmanager/internal/config"
	"dcsmanager/internal/srs"
)

func TestSRSSettingsPersistAndApply(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DCSMANAGER_DATA_ROOT", root)
	switcher := srs.NewSwitcher(context.Background())
	s := &Server{
		cfg:  config.Config{SRSTimeout: time.Second, SRSLLMTimeout: time.Second, SRSLLMMaxTokens: 10},
		hub:  newHub(),
		srs:  switcher,
		mode: "desktop",
	}

	rec := httptest.NewRecorder()
	s.handleSRSSettings(rec, httptest.NewRequest(http.MethodGet, "/api/srs/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", rec.Code, rec.Body.String())
	}

	body := `{"enabled":true,"aiComment":true,"exe":"\"C:\\SRS\\DCS-SR-ExternalAudio.exe\"","freq":"251.0","modulation":"AM","coalition":"red","port":5002,"name":"Range","volume":1,"tts":"http","ttsUrl":"http://kellerflix:8880/v1/audio/speech","ttsModel":"kokoro","ttsVoice":"ff_siwis","ttsFormat":"wav","llmUrl":"http://kellerflix:4000/v1","llmModel":"","llmToken":"secret","coalesce":"aggregate","announce":"all","trainingOnly":false}`
	rec = httptest.NewRecorder()
	s.handleSRSSettings(rec, httptest.NewRequest(http.MethodPut, "/api/srs/settings", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", rec.Code, rec.Body.String())
	}
	var response struct {
		OK       bool `json:"ok"`
		Settings struct {
			Enabled   bool   `json:"enabled"`
			Coalition string `json:"coalition"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.OK || !response.Settings.Enabled || response.Settings.Coalition != "red" {
		t.Fatalf("response = %+v", response)
	}
	store, err := config.ReadUserSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !store.Radio.Configured || !store.Radio.Enabled || store.Radio.Coalition != "red" || store.Radio.TTSVoice != "ff_siwis" {
		t.Fatalf("stored settings = %+v", store.Radio)
	}
	if store.Radio.Exe != `C:\SRS\DCS-SR-ExternalAudio.exe` {
		t.Fatalf("exe was not cleaned: %q", store.Radio.Exe)
	}
	if store.Radio.LLMModel != "nemotron-mini:4b" {
		t.Fatalf("default model = %q", store.Radio.LLMModel)
	}
	if store.Radio.TrainingOnly == nil || *store.Radio.TrainingOnly {
		t.Fatalf("trainingOnly = %v, want false", store.Radio.TrainingOnly)
	}
	if switcher.Status().Coalition != 1 {
		t.Fatalf("runtime coalition = %d", switcher.Status().Coalition)
	}
	if s.srsConfig(store.Radio).TrainingOnly {
		t.Fatal("trainingOnly=false was not applied to the runtime config")
	}
}
