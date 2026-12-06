package api

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"

	"dcsmanager/internal/config"
)

type mcpSettingsResponse struct {
	Enabled         bool   `json:"enabled"`
	Template        string `json:"template"`
	DefaultTemplate string `json:"defaultTemplate"`
	Rendered        string `json:"rendered"`
	Exe             string `json:"exe"`
	URL             string `json:"url"`
	Endpoint        string `json:"endpoint"`
}

func (s *Server) mcpAllowed() bool {
	s.mcpMu.RLock()
	defer s.mcpMu.RUnlock()
	if s.mcpEnabled == nil {
		return true
	}
	return *s.mcpEnabled
}

func (s *Server) mcpTemplateValue() string {
	s.mcpMu.RLock()
	defer s.mcpMu.RUnlock()
	if strings.TrimSpace(s.mcpTemplate) == "" {
		return config.DefaultMCPTemplate
	}
	return s.mcpTemplate
}

func (s *Server) setMCP(enabled bool, template string) {
	s.mcpMu.Lock()
	s.mcpEnabled = &enabled
	s.mcpTemplate = strings.TrimSpace(template)
	s.mcpMu.Unlock()
}

func managerURL(addr string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || port == "" {
		return "http://127.0.0.1:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func mcpResponse(enabled bool, template, url string) mcpSettingsResponse {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		exe = "dcsmanager"
	}
	effective := strings.TrimSpace(template)
	if effective == "" {
		effective = config.DefaultMCPTemplate
	}
	if strings.TrimSpace(url) == "" {
		url = "http://127.0.0.1:8080"
	}
	endpoint := url + "/api/mcp"
	return mcpSettingsResponse{
		Enabled:         enabled,
		Template:        effective,
		DefaultTemplate: config.DefaultMCPTemplate,
		Rendered:        renderMCPTemplate(effective, exe, url, endpoint),
		Exe:             exe,
		URL:             url,
		Endpoint:        endpoint,
	}
}

func (s *Server) currentMCPResponse() mcpSettingsResponse {
	return mcpResponse(s.mcpAllowed(), s.mcpTemplateValue(), managerURL(s.cfg.HTTPAddr))
}

func renderMCPTemplate(template, exe, url, endpoint string) string {
	replacer := strings.NewReplacer(
		"{{exe}}", jsonEscape(exe),
		"{{url}}", jsonEscape(url),
		"{{endpoint}}", jsonEscape(endpoint),
	)
	return replacer.Replace(template)
}

func jsonEscape(value string) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	return string(raw[1 : len(raw)-1])
}

// handleMCPSettings reads or updates the desktop MCP configuration. Saving
// applies immediately to /api/mcp; the stdio command reads settings.json when
// it starts.
func (s *Server) handleMCPSettings(w http.ResponseWriter, r *http.Request) {
	if s.Mode() == "server" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPut && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, PUT")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET or PUT required"})
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{"settings": s.currentMCPResponse()})
		return
	}
	var incoming struct {
		Enabled  *bool  `json:"enabled"`
		Template string `json:"template"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body: " + err.Error()})
		return
	}
	template := strings.TrimSpace(incoming.Template)
	if len(template) > 64<<10 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "template is too large"})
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
	enabled := s.mcpAllowed()
	if incoming.Enabled != nil {
		enabled = *incoming.Enabled
	}
	user.MCP.Enabled = &enabled
	user.MCP.Template = template
	if err := config.WriteUserSettings(root, user); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.setMCP(enabled, template)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"settings": mcpResponse(enabled, template, managerURL(s.cfg.HTTPAddr)),
	})
}
