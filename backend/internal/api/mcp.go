package api

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"

	"dcsmanager/internal/mcp"
)

// handleMCP is the streamable-HTTP transport of the MCP server. It accepts one
// JSON-RPC message and answers with one JSON response; notifications get 202.
//
// Tool calls are proxied to the local REST API through the request's Host, so
// the agent observes exactly the same data as the UI.
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if s.Mode() == "server" {
		s.handleSchoolMCP(w, r)
		return
	}
	if !s.mcpAllowed() {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req mcp.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      nil,
			"error":   map[string]any{"code": -32700, "message": "parse error: " + err.Error()},
		})
		return
	}

	token := s.cfg.APIToken
	if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(header, "Bearer ") {
		token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	}
	// Call the socket that actually accepted this request, not the Host header:
	// behind a reverse proxy or a LAN name, the Host is not necessarily dialable
	// from the manager itself.
	host := ""
	if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		if h, p, err := net.SplitHostPort(addr.String()); err == nil {
			if h == "" || h == "0.0.0.0" || h == "::" {
				h = "127.0.0.1"
			}
			host = net.JoinHostPort(h, p)
		}
	}
	if host == "" {
		host = r.Host
	}
	if host == "" {
		host = s.cfg.HTTPAddr
	}
	base := "http://" + host
	srv := mcp.NewServer(mcp.Options{BaseURL: base, Token: token, Version: s.version})
	resp := srv.Handle(r.Context(), req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
