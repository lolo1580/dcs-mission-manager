package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"dcsmanager/internal/auth"
	"dcsmanager/internal/db"
	"dcsmanager/internal/mcp"
	"dcsmanager/internal/school"
)

const mcpPerMin = 120

// mcpPrincipal authenticates an MCP token. MCP tokens are only valid on the
// server profile and only on /api/mcp.
func (s *Server) mcpPrincipal(w http.ResponseWriter, r *http.Request) (auth.TokenPrincipal, bool) {
	token := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if token == "" {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(header, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		}
	}
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "X-API-Key or Authorization: Bearer is required"})
		return auth.TokenPrincipal{}, false
	}
	hash := auth.HashToken(token)
	principal, err := s.auth.APITokenPrincipal(hash, time.Now().UnixMilli())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired API token"})
		return auth.TokenPrincipal{}, false
	}
	_ = s.auth.TouchAPIToken(hash)
	if principal.Kind != auth.TokenKindMCP || !principal.HasScope(auth.ScopeSchoolRead) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "this token cannot use the MCP endpoint"})
		return auth.TokenPrincipal{}, false
	}
	return principal, true
}

func (s *Server) mcpAllow(tokenID int64, now time.Time) bool {
	s.homepageMu.Lock()
	defer s.homepageMu.Unlock()
	if s.mcpRate == nil {
		s.mcpRate = make(map[int64]*homepageWindow)
	}
	window := s.mcpRate[tokenID]
	if window == nil || now.Sub(window.start) >= time.Minute {
		s.mcpRate[tokenID] = &homepageWindow{start: now, count: 1}
		return true
	}
	if window.count >= mcpPerMin {
		return false
	}
	window.count++
	return true
}

// handleSchoolMCP is the Docker/server MCP transport. The desktop keeps its
// local range/landing MCP endpoint; the server exposes the shared École &
// Culture G content instead.
func (s *Server) handleSchoolMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	principal, ok := s.mcpPrincipal(w, r)
	if !ok {
		return
	}
	if !s.mcpAllow(principal.TokenID, time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many MCP requests"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req mcp.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusOK, mcp.Response{
			JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &mcp.RPCError{Code: -32700, Message: "parse error: " + err.Error()},
		})
		return
	}
	if !req.HasID() {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	resp := s.dispatchSchoolMCP(r.Context(), principal, req)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) dispatchSchoolMCP(ctx context.Context, principal auth.TokenPrincipal, req mcp.Request) *mcp.Response {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		protocol := params.ProtocolVersion
		if protocol == "" {
			protocol = "2024-11-05"
		}
		return mcpOK(req.ID, map[string]any{
			"protocolVersion": protocol,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{
				"name": "dcsmanager-school", "version": s.version,
			},
		})
	case "ping":
		return mcpOK(req.ID, map[string]any{})
	case "tools/list":
		return mcpOK(req.ID, map[string]any{"tools": schoolToolDefinitions()})
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return mcpRPCError(req.ID, -32602, "invalid params: "+err.Error())
		}
		_ = s.auth.Audit(principal.User.ID, "mcp.call",
			fmt.Sprintf("token=%d tool=%s", principal.TokenID, params.Name))
		result, err := callSchoolTool(ctx, s.auth, principal, params.Name, params.Arguments)
		if err != nil {
			return mcpOK(req.ID, map[string]any{
				"content": []map[string]string{{"type": "text", "text": "error: " + err.Error()}},
				"isError": true,
			})
		}
		return mcpOK(req.ID, map[string]any{
			"content": []map[string]string{{"type": "text", "text": result}},
			"isError": false,
		})
	case "resources/list":
		return mcpOK(req.ID, map[string]any{"resources": []any{}})
	case "prompts/list":
		return mcpOK(req.ID, map[string]any{"prompts": []any{}})
	default:
		return mcpRPCError(req.ID, -32601, fmt.Sprintf("method %q not found", req.Method))
	}
}

func mcpOK(id json.RawMessage, result any) *mcp.Response {
	return &mcp.Response{JSONRPC: "2.0", ID: id, Result: result}
}

func mcpRPCError(id json.RawMessage, code int, message string) *mcp.Response {
	return &mcp.Response{JSONRPC: "2.0", ID: id, Error: &mcp.RPCError{Code: code, Message: message}}
}

func schoolToolDefinitions() []map[string]any {
	read := func(name, description string, properties map[string]any) map[string]any {
		return map[string]any{
			"name": name, "description": description,
			"inputSchema": objectSchema(properties),
		}
	}
	return []map[string]any{
		read("list_taxonomy", "List the domains and eras used by the squadron's École & Culture G content.", nil),
		read("search_items", "Search published lessons, fact sheets and quizzes. Returns summaries without the full body.", map[string]any{
			"kind":    propSchema("string", "lesson, card or quiz"),
			"domain":  propSchema("string", "Domain slug, e.g. avions."),
			"era":     propSchema("string", "Era slug, e.g. coldwar."),
			"country": propSchema("string", "Country name."),
			"q":       propSchema("string", "Free-text search."),
			"limit":   propSchema("integer", "Maximum results, default 20, maximum 100."),
			"offset":  propSchema("integer", "Pagination offset."),
		}),
		read("get_item", "Read one lesson, fact sheet or quiz. Quiz answers are hidden unless you own the item.", map[string]any{
			"uid": propSchema("string", "Content uid."),
		}),
		read("get_my_progress", "Return the calling member's lesson and fact-sheet progress.", nil),
		read("get_leaderboard", "Return the squadron École ranking.", map[string]any{
			"limit": propSchema("integer", "Maximum entries, default 10, maximum 50."),
		}),
		{
			"name":        "create_item",
			"description": "Propose a lesson, fact sheet or quiz. The submission is pending administrator approval. Requires the school:write scope.",
			"inputSchema": objectSchema(map[string]any{
				"kind":         propSchema("string", "lesson, card or quiz."),
				"title":        propSchema("string", "Title."),
				"summary":      propSchema("string", "Short summary."),
				"bodyMd":       propSchema("string", "Markdown body."),
				"domain":       propSchema("string", "Domain slug."),
				"era":          propSchema("string", "Era slug."),
				"country":      propSchema("string", "Country."),
				"manufacturer": propSchema("string", "Manufacturer."),
				"specs":        propSchema("array", "Specifications: [{label,value,unit}]."),
				"sources":      propSchema("array", "Sources: [{label,url}]."),
				"tags":         propSchema("array", "Tags."),
				"imageUrl":     propSchema("string", "Image URL."),
				"links":        propSchema("array", "Related content uids."),
				"questions":    propSchema("array", "Quiz questions: [{prompt,choices,correctIndex,explanation}]."),
			}),
		},
		{
			"name":        "update_item",
			"description": "Update one of your items. A published item becomes a pending revision; the live version stays online. Requires school:write.",
			"inputSchema": objectSchema(map[string]any{
				"uid":          propSchema("string", "Content uid."),
				"kind":         propSchema("string", "lesson, card or quiz."),
				"title":        propSchema("string", "Title."),
				"summary":      propSchema("string", "Short summary."),
				"bodyMd":       propSchema("string", "Markdown body."),
				"domain":       propSchema("string", "Domain slug."),
				"era":          propSchema("string", "Era slug."),
				"country":      propSchema("string", "Country."),
				"manufacturer": propSchema("string", "Manufacturer."),
				"specs":        propSchema("array", "Specifications."),
				"sources":      propSchema("array", "Sources."),
				"tags":         propSchema("array", "Tags."),
				"imageUrl":     propSchema("string", "Image URL."),
				"links":        propSchema("array", "Related content uids."),
				"questions":    propSchema("array", "Quiz questions."),
			}),
		},
	}
}

func objectSchema(properties map[string]any) map[string]any {
	if properties == nil {
		properties = map[string]any{}
	}
	return map[string]any{"type": "object", "properties": properties}
}

func propSchema(kind, description string) map[string]any {
	return map[string]any{"type": kind, "description": description}
}

func callSchoolTool(ctx context.Context, store *db.DB, principal auth.TokenPrincipal, name string, args map[string]any) (string, error) {
	admin := principal.User.Role == auth.RoleAdmin
	viewer := principal.User.ID
	switch name {
	case "list_taxonomy":
		list, err := store.SchoolTaxonomy()
		if err != nil {
			return "", err
		}
		return jsonText(map[string]any{"taxonomy": list})
	case "search_items":
		var req struct {
			Kind    string `json:"kind"`
			Domain  string `json:"domain"`
			Era     string `json:"era"`
			Country string `json:"country"`
			Query   string `json:"q"`
			Limit   int    `json:"limit"`
			Offset  int    `json:"offset"`
		}
		if err := decodeMCPArgs(args, &req); err != nil {
			return "", err
		}
		if req.Limit <= 0 || req.Limit > 100 {
			req.Limit = 20
		}
		list, err := store.SchoolItems(school.Filter{
			Kind: req.Kind, Domain: req.Domain, Era: req.Era, Country: req.Country,
			Query: req.Query, ViewerID: viewer, Admin: admin, Limit: req.Limit, Offset: req.Offset,
		})
		if err != nil {
			return "", err
		}
		return jsonText(map[string]any{"count": len(list), "items": list})
	case "get_item":
		uid, _ := args["uid"].(string)
		if strings.TrimSpace(uid) == "" {
			return "", errors.New("uid is required")
		}
		item, err := store.SchoolItem(uid, viewer, admin)
		if err != nil {
			return "", err
		}
		return jsonText(publicSchoolItem(item, viewer, admin))
	case "get_my_progress":
		progress, err := store.SchoolProgress(viewer)
		if err != nil {
			return "", err
		}
		return jsonText(map[string]any{"progress": progress})
	case "get_leaderboard":
		limit := 10
		if v, ok := args["limit"].(float64); ok && v > 0 {
			limit = int(v)
			if limit > 50 {
				limit = 50
			}
		}
		board, err := store.SchoolLeaderboard(limit)
		if err != nil {
			return "", err
		}
		return jsonText(map[string]any{"leaderboard": board})
	case "create_item":
		if !principal.HasScope(auth.ScopeSchoolWrite) {
			return "", errors.New("the school:write scope is required")
		}
		var item school.Item
		if err := decodeMCPArgs(args, &item); err != nil {
			return "", err
		}
		created, err := store.CreateSchoolItem(viewer, item)
		if err != nil {
			return "", err
		}
		return jsonText(created)
	case "update_item":
		if !principal.HasScope(auth.ScopeSchoolWrite) {
			return "", errors.New("the school:write scope is required")
		}
		uid, _ := args["uid"].(string)
		if strings.TrimSpace(uid) == "" {
			return "", errors.New("uid is required")
		}
		var item school.Item
		if err := decodeMCPArgs(args, &item); err != nil {
			return "", err
		}
		updated, err := store.UpdateSchoolItem(uid, viewer, admin, item)
		if err != nil {
			return "", err
		}
		return jsonText(publicSchoolItem(updated, viewer, admin))
	default:
		return "", fmt.Errorf("tool %q not found", name)
	}
}

func decodeMCPArgs(args map[string]any, dst any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func jsonText(v any) (string, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(body), nil
}
