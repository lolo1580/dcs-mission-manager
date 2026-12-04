package api

import (
	"net/http"
	"strings"

	"dcsmanager/internal/config"
	"dcsmanager/internal/llm"
	"dcsmanager/internal/srs"
	"dcsmanager/internal/training"
	"dcsmanager/internal/tts"
)

// radioFromConfig turns the startup configuration into the editable shape used
// by the Settings tab. It is also the fallback when settings.json has no radio
// section yet.
func radioFromConfig(cfg config.Config) config.RadioSettings {
	ai := cfg.RangeAIComment
	trainingOnly := cfg.SRSTrainingOnly
	return config.RadioSettings{
		Enabled:      cfg.SRSEnabled,
		AIComment:    &ai,
		Exe:          cfg.SRSExe,
		Freq:         cfg.SRSFreq,
		Modulation:   cfg.SRSModulation,
		Coalition:    coalitionName(cfg.SRSCoalition),
		Port:         cfg.SRSPort,
		Name:         cfg.SRSName,
		Volume:       cfg.SRSVolume,
		Speed:        cfg.SRSSpeed,
		Lang:         cfg.SRSLang,
		TTS:          cfg.SRSTTS,
		TTSURL:       cfg.SRSTTSURL,
		TTSToken:     cfg.SRSTTSToken,
		TTSModel:     cfg.SRSTTSModel,
		TTSVoice:     cfg.SRSTTSVoice,
		TTSFormat:    cfg.SRSTTSFormat,
		LLMURL:       cfg.SRSLLMURL,
		LLMToken:     cfg.SRSLLMToken,
		LLMModel:     cfg.SRSLLMModel,
		AgentURL:     cfg.SRSAgentURL,
		AgentToken:   cfg.SRSAgentToken,
		Coalesce:     cfg.SRSCoalesce,
		Announce:     cfg.SRSAnnounce,
		TrainingOnly: &trainingOnly,
	}
}

func coalitionName(value int) string {
	switch value {
	case 0:
		return "spectators"
	case 1:
		return "red"
	default:
		return "blue"
	}
}

// srsConfig builds the runtime configuration from the editable settings.
func (s *Server) srsConfig(r config.RadioSettings) srs.Config {
	trainingOnly := s.cfg.SRSTrainingOnly
	if r.TrainingOnly != nil {
		trainingOnly = *r.TrainingOnly
	}
	return srs.Config{
		Enabled:          r.Enabled,
		ExePath:          r.Exe,
		Freq:             r.Freq,
		Modulation:       r.Modulation,
		Coalition:        srs.ParseCoalition(r.Coalition),
		Port:             r.Port,
		Name:             r.Name,
		Volume:           r.Volume,
		Speed:            r.Speed,
		Lang:             r.Lang,
		Gender:           s.cfg.SRSGender,
		Voice:            s.cfg.SRSVoice,
		TTS:              r.TTS,
		TTSCommand:       s.cfg.SRSTTSCommand,
		TTSURL:           r.TTSURL,
		TTSToken:         r.TTSToken,
		TTSModel:         r.TTSModel,
		TTSVoice:         r.TTSVoice,
		TTSFormat:        r.TTSFormat,
		TTSTimeout:       s.cfg.SRSTTSTimeout,
		LLMURL:           r.LLMURL,
		LLMToken:         r.LLMToken,
		LLMModel:         r.LLMModel,
		AgentURL:         r.AgentURL,
		AgentToken:       r.AgentToken,
		Coalesce:         r.Coalesce,
		MinGap:           s.cfg.SRSMinGap,
		AggregateWindow:  s.cfg.SRSAggregateWindow,
		Timeout:          s.cfg.SRSTimeout,
		TransmitAtTarget: s.cfg.SRSTransmitAtTarget,
		Announce:         r.Announce,
		TrainingOnly:     trainingOnly,
	}
}

// handleSRSSettings reads or writes the SRS/AI configuration stored in
// settings.json. Saving reconfigures the announcer immediately.
//
//	GET /api/srs/settings
//	PUT /api/srs/settings  {enabled, aiComment, exe, freq, ...}
func (s *Server) handleSRSSettings(w http.ResponseWriter, r *http.Request) {
	if s.Mode() == "server" {
		http.NotFound(w, r)
		return
	}
	root, err := config.UserDataRoot()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	user, err := config.ReadUserSettings(root)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	if r.Method == http.MethodGet {
		settings := user.Radio
		if !radioConfigured(settings) {
			settings = radioFromConfig(s.cfg)
		}
		if settings.TrainingOnly == nil {
			value := s.cfg.SRSTrainingOnly
			settings.TrainingOnly = &value
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"settings": settings,
			"status":   s.srsStatus(),
		})
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, PUT")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or PUT"})
		return
	}

	var incoming config.RadioSettings
	if err := decodeJSONBody(r, &incoming); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if incoming.Port < 0 || incoming.Port > 65535 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "port must be between 1 and 65535"})
		return
	}
	// Paths pasted from Explorer are often surrounded by quotes; leaving them in
	// produced "CreateFile ... syntax is incorrect" in the SRS executable.
	incoming.Exe = strings.Trim(strings.TrimSpace(incoming.Exe), `"`)
	incoming.AgentURL = strings.TrimRight(strings.TrimSpace(incoming.AgentURL), "/")
	incoming.TTSURL = strings.TrimSpace(incoming.TTSURL)
	incoming.LLMURL = strings.TrimSpace(incoming.LLMURL)
	incoming.Freq = strings.TrimSpace(incoming.Freq)
	if incoming.Freq == "" {
		incoming.Freq = "251.0"
	}
	incoming.Lang = strings.TrimSpace(incoming.Lang)
	if incoming.Lang == "" {
		incoming.Lang = "en-US"
	}
	if strings.TrimSpace(incoming.LLMModel) == "" {
		incoming.LLMModel = "nemotron-mini:4b"
	}
	if strings.TrimSpace(incoming.TTSModel) == "" {
		incoming.TTSModel = "kokoro"
	}
	if strings.TrimSpace(incoming.TTSFormat) == "" {
		incoming.TTSFormat = "wav"
	}
	if strings.TrimSpace(incoming.TTSVoice) == "" {
		incoming.TTSVoice = tts.VoiceForLang(incoming.Lang)
	}
	// The radio is English-only: keep the text language aligned with the
	// selected English voice so a US/UK voice never reads French text.
	switch {
	case strings.HasPrefix(strings.ToLower(incoming.TTSVoice), "bf_"),
		strings.HasPrefix(strings.ToLower(incoming.TTSVoice), "bm_"):
		incoming.Lang = "en-GB"
	case strings.HasPrefix(strings.ToLower(incoming.TTSVoice), "af_"),
		strings.HasPrefix(strings.ToLower(incoming.TTSVoice), "am_"):
		incoming.Lang = "en-US"
	}
	incoming.Modulation = strings.ToUpper(strings.TrimSpace(incoming.Modulation))
	if incoming.Modulation != "FM" {
		incoming.Modulation = "AM"
	}
	incoming.TTS = strings.ToLower(strings.TrimSpace(incoming.TTS))
	switch incoming.TTS {
	case "native", "external", "http", "off":
	default:
		incoming.TTS = "native"
	}
	incoming.Coalesce = strings.ToLower(strings.TrimSpace(incoming.Coalesce))
	switch incoming.Coalesce {
	case "off", "latest", "aggregate":
	default:
		incoming.Coalesce = "aggregate"
	}
	incoming.Announce = strings.ToLower(strings.TrimSpace(incoming.Announce))
	switch incoming.Announce {
	case "all", "scored", "poor":
	default:
		incoming.Announce = "all"
	}
	if incoming.Volume <= 0 || incoming.Volume > 1 {
		incoming.Volume = 1
	}
	if incoming.Speed == 0 {
		incoming.Speed = 1
	}
	incoming.Coalition = strings.ToLower(strings.TrimSpace(incoming.Coalition))
	if incoming.Coalition == "" {
		incoming.Coalition = "red"
	}
	if incoming.TrainingOnly == nil {
		value := s.cfg.SRSTrainingOnly
		incoming.TrainingOnly = &value
	}

	incoming.Configured = true
	user.Radio = incoming
	if err := config.WriteUserSettings(root, user); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	if s.srs != nil {
		s.srs.Configure(s.srsConfig(incoming))
	}
	s.applyAICommenter(incoming)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"settings": incoming,
		"status":   s.srsStatus(),
	})
}

func (s *Server) srsStatus() any {
	if s.srs == nil {
		return map[string]any{"enabled": false}
	}
	return s.srs.Status()
}

// applyAICommenter swaps the training listener's commenter at runtime. A nil
// commenter (AI disabled or no endpoint) makes the next pass use the
// deterministic phrase.
func (s *Server) applyAICommenter(r config.RadioSettings) {
	if s.rangeIngest == nil {
		return
	}
	enabled := true
	if r.AIComment != nil {
		enabled = *r.AIComment
	}
	if !enabled || strings.TrimSpace(r.LLMURL) == "" {
		s.rangeIngest.SetCommenter(nil)
		return
	}
	s.rangeIngest.SetCommenter(training.NewLLMCommenter(llm.New(llm.Config{
		BaseURL:   r.LLMURL,
		Token:     r.LLMToken,
		Model:     r.LLMModel,
		Timeout:   s.cfg.SRSLLMTimeout,
		MaxTokens: s.cfg.SRSLLMMaxTokens,
	}), r.Lang))
}

func radioConfigured(r config.RadioSettings) bool {
	return r.Configured
}
