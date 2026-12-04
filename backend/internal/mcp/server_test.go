package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInitializeAndToolsList(t *testing.T) {
	srv := NewServer(Options{BaseURL: "http://127.0.0.1:1", Version: "9.9.9"})
	resp := srv.Handle(context.Background(), Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Method:  "initialize",
		Params:  json.RawMessage(`{"protocolVersion":"2024-11-05"}`),
	})
	if resp == nil || resp.Error != nil {
		t.Fatalf("initialize: %+v", resp)
	}
	result := resp.Result.(map[string]any)
	info := result["serverInfo"].(map[string]any)
	if info["name"] != "dcsmanager-range" || info["version"] != "9.9.9" {
		t.Fatalf("serverInfo = %+v", info)
	}

	list := srv.Handle(context.Background(), Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("2"),
		Method:  "tools/list",
	})
	tools := list.Result.(map[string]any)["tools"].([]Tool)
	if len(tools) != 12 {
		t.Fatalf("tools = %d, want 12", len(tools))
	}
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"get_recent_range_passes", "analyze_weapon_accuracy", "debrief_last_session", "range_ai_usage", "landing_overview", "get_recent_landings"} {
		if !names[want] {
			t.Fatalf("missing tool %q", want)
		}
	}
}

func TestNotificationHasNoResponse(t *testing.T) {
	srv := NewServer(Options{})
	if resp := srv.Handle(context.Background(), Request{Method: "notifications/initialized"}); resp != nil {
		t.Fatalf("notification returned %+v", resp)
	}
}

func TestToolCallProxiesAPI(t *testing.T) {
	var gotAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/api/range/overview" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("aircraft") != "FA-18C_hornet" || r.URL.Query().Get("days") != "30" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"enabled":true,"overview":{"passes":12,"cepM":42}}`))
	}))
	defer api.Close()

	srv := NewServer(Options{BaseURL: api.URL, Token: "secret"})
	resp := srv.Handle(context.Background(), Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("3"),
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"range_overview","arguments":{"aircraft":"FA-18C_hornet","days":30}}`),
	})
	if resp == nil || resp.Error != nil {
		t.Fatalf("call: %+v", resp)
	}
	result := resp.Result.(map[string]any)
	if result["isError"] != false {
		t.Fatalf("isError = %v", result["isError"])
	}
	content := result["content"].([]map[string]string)
	if !strings.Contains(content[0]["text"], `"passes": 12`) {
		t.Fatalf("content = %q", content[0]["text"])
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("authorization = %q", gotAuth)
	}
}

func TestLandingToolCallProxiesAPI(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/landing/recent" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("airfield") != "Kutaisi" || r.URL.Query().Get("limit") != "5" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"enabled":true,"landings":[{"airfield":"Kutaisi","score":96}]}`))
	}))
	defer api.Close()

	srv := NewServer(Options{BaseURL: api.URL})
	resp := srv.Handle(context.Background(), Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("5"),
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"get_recent_landings","arguments":{"airfield":"Kutaisi","limit":5}}`),
	})
	if resp == nil || resp.Error != nil {
		t.Fatalf("call: %+v", resp)
	}
	result := resp.Result.(map[string]any)
	if result["isError"] != false {
		t.Fatalf("isError = %v", result["isError"])
	}
	content := result["content"].([]map[string]string)
	if !strings.Contains(content[0]["text"], `"score": 96`) {
		t.Fatalf("content = %q", content[0]["text"])
	}
}

func TestToolCallReportsAPIError(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer api.Close()
	srv := NewServer(Options{BaseURL: api.URL})
	resp := srv.Handle(context.Background(), Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("4"),
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"range_overview","arguments":{}}`),
	})
	result := resp.Result.(map[string]any)
	if result["isError"] != true {
		t.Fatalf("isError = %v", result["isError"])
	}
}
