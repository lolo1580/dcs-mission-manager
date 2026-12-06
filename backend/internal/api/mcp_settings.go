package api

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"

	"dcsmanager/internal/config"
)

type mcpTemplatePreset struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Template string `json:"template"`
}

type mcpSettingsResponse struct {
	Enabled         bool                `json:"enabled"`
	Template        string              `json:"template"`
	DefaultTemplate string              `json:"defaultTemplate"`
	Rendered        string              `json:"rendered"`
	URL             string              `json:"url"`
	Endpoint        string              `json:"endpoint"`
	MooseLua        string              `json:"mooseLua,omitempty"`
	Templates       []mcpTemplatePreset `json:"templates"`
}

func mcpTemplatePresets() []mcpTemplatePreset {
	return []mcpTemplatePreset{
		{ID: "opencode", Label: "OpenCode", Template: config.DefaultMCPTemplate},
		{ID: "claude", Label: "Claude Desktop / Cursor / Hermes", Template: `{
  "mcpServers": {
    "dcsmanager": {
      "command": "dcsmanager",
      "args": ["mcp"],
      "env": {
        "DCSMANAGER_MCP_API_URL": "{{url}}"
      }
    }
  }
}`},
		{ID: "codex", Label: "Codex", Template: `[mcp_servers.dcsmanager]
command = "dcsmanager"
args = ["mcp"]

[mcp_servers.dcsmanager.env]
DCSMANAGER_MCP_API_URL = "{{url}}"`},
		{ID: "hermes", Label: "Hermes", Template: `mcp_servers:
  dcsmanager:
    command: "dcsmanager"
    args: ["mcp"]
    env:
      DCSMANAGER_MCP_API_URL: "{{url}}"`},
	}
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

func (s *Server) setMCP(enabled bool, template, mooseLua string) {
	s.mcpMu.Lock()
	s.mcpEnabled = &enabled
	s.mcpTemplate = strings.TrimSpace(template)
	s.mcpMooseLua = strings.TrimSpace(mooseLua)
	s.mcpMu.Unlock()
}

func (s *Server) mcpMooseLuaValue() string {
	s.mcpMu.RLock()
	defer s.mcpMu.RUnlock()
	return strings.TrimSpace(s.mcpMooseLua)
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

func mcpResponse(enabled bool, template, mooseLua, url string) mcpSettingsResponse {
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
		Rendered:        renderMCPTemplate(effective, url, endpoint),
		URL:             url,
		Endpoint:        endpoint,
		MooseLua:        mooseLua,
		Templates:       mcpTemplatePresets(),
	}
}

func (s *Server) currentMCPResponse() mcpSettingsResponse {
	return mcpResponse(s.mcpAllowed(), s.mcpTemplateValue(), s.mcpMooseLuaValue(), managerURL(s.cfg.HTTPAddr))
}

func renderMCPTemplate(template, url, endpoint string) string {
	replacer := strings.NewReplacer(
		// Older saved templates used {{exe}}. Resolve it to the neutral command
		// name so a personal Windows path never reaches the UI or clipboard.
		"{{exe}}", "dcsmanager",
		"{{command}}", "dcsmanager",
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
		MooseLua string `json:"mooseLua"`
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
	user.MCP.MooseLua = strings.TrimSpace(incoming.MooseLua)
	if err := config.WriteUserSettings(root, user); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.setMCP(enabled, template, incoming.MooseLua)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"settings": mcpResponse(enabled, template, incoming.MooseLua, managerURL(s.cfg.HTTPAddr)),
	})
}
