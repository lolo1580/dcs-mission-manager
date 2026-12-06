package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dcsmanager/internal/config"
)

func TestMCPSettingsToggleAndTemplate(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DCSMANAGER_DATA_ROOT", root)
	s := &Server{cfg: config.Config{HTTPAddr: "127.0.0.1:18080"}, mode: "desktop", hub: newHub()}

	rec := httptest.NewRecorder()
	s.handleMCPSettings(rec, httptest.NewRequest(http.MethodGet, "/api/mcp/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Settings mcpSettingsResponse `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Settings.Enabled || got.Settings.Endpoint != "http://127.0.0.1:18080/api/mcp" {
		t.Fatalf("settings = %+v", got.Settings)
	}
	if strings.Contains(got.Settings.Rendered, "{{") || !strings.Contains(got.Settings.Rendered, `"type": "local"`) {
		t.Fatalf("rendered = %q", got.Settings.Rendered)
	}
	if strings.Contains(got.Settings.Rendered, "Users") || !strings.Contains(got.Settings.Rendered, `"dcsmanager"`) {
		t.Fatalf("rendered leaked a personal path: %q", got.Settings.Rendered)
	}
	if len(got.Settings.Templates) < 4 {
		t.Fatalf("client presets = %+v", got.Settings.Templates)
	}

	body := `{"enabled":false,"template":"{\"url\":\"{{url}}\",\"endpoint\":\"{{endpoint}}\"}","mooseLua":"D:\\DCS Mod\\Tech\\Moose.lua"}`
	rec = httptest.NewRecorder()
	s.handleMCPSettings(rec, httptest.NewRequest(http.MethodPut, "/api/mcp/settings", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", rec.Code, rec.Body.String())
	}
	if s.mcpAllowed() {
		t.Fatal("MCP should be disabled")
	}
	rec = httptest.NewRecorder()
	s.handleMCP(rec, httptest.NewRequest(http.MethodPost, "/api/mcp", strings.NewReader(`{}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled MCP status = %d", rec.Code)
	}

	user, err := config.ReadUserSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	if user.MCP.Enabled == nil || *user.MCP.Enabled {
		t.Fatalf("stored enabled = %v", user.MCP.Enabled)
	}
	if !strings.Contains(user.MCP.Template, "{{endpoint}}") {
		t.Fatalf("stored template = %q", user.MCP.Template)
	}
	if user.MCP.MooseLua != `D:\DCS Mod\Tech\Moose.lua` {
		t.Fatalf("stored mooseLua = %q", user.MCP.MooseLua)
	}
	if got.Settings.MooseLua != "" { // initial response before the PUT
		t.Fatalf("initial mooseLua = %q", got.Settings.MooseLua)
	}

	// Re-enable with an empty template: the default is used again.
	rec = httptest.NewRecorder()
	s.handleMCPSettings(rec, httptest.NewRequest(http.MethodPut, "/api/mcp/settings", strings.NewReader(`{"enabled":true,"template":""}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("re-enable status = %d", rec.Code)
	}
	if !s.mcpAllowed() || !strings.Contains(s.mcpTemplateValue(), `"dcsmanager"`) {
		t.Fatalf("MCP was not restored: enabled=%v template=%q", s.mcpAllowed(), s.mcpTemplateValue())
	}
	if strings.Contains(s.mcpTemplateValue(), "Users") {
		t.Fatalf("default template leaked a personal path: %q", s.mcpTemplateValue())
	}
}

func TestMCPSettingsRejectsServerMode(t *testing.T) {
	s := &Server{mode: "server", hub: newHub()}
	rec := httptest.NewRecorder()
	s.handleMCPSettings(rec, httptest.NewRequest(http.MethodGet, "/api/mcp/settings", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("server mode status = %d", rec.Code)
	}
}
