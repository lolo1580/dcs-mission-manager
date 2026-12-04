package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"dcsmanager/internal/auth"
	"dcsmanager/internal/category"
	"dcsmanager/internal/mcp"
	"dcsmanager/internal/school"
	"dcsmanager/internal/stats"
)

func createMCPToken(t *testing.T, s *Server, userID int64, plain string, scopes []string) {
	t.Helper()
	if _, err := s.auth.CreateAPIToken(userID, "MCP", auth.HashToken(plain), auth.TokenKindMCP, scopes, 0); err != nil {
		t.Fatalf("create MCP token: %v", err)
	}
}

func mcpRequest(s *Server, token, method string, params any) *httptest.ResponseRecorder {
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		body["params"] = params
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/mcp", bytes.NewReader(raw))
	if token != "" {
		req.Header.Set("X-API-Key", token)
	}
	rec := httptest.NewRecorder()
	s.handleMCP(rec, req)
	return rec
}

func mcpCall(s *Server, token, tool string, args map[string]any) map[string]any {
	rec := mcpRequest(s, token, "tools/call", map[string]any{"name": tool, "arguments": args})
	var resp mcp.Response
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	result, _ := resp.Result.(map[string]any)
	return result
}

func mcpText(t *testing.T, result map[string]any) string {
	t.Helper()
	content, ok := result["content"].([]any)
	if !ok || len(content) == 0 {
		t.Fatalf("no MCP content: %#v", result)
	}
	part, _ := content[0].(map[string]any)
	text, _ := part["text"].(string)
	return text
}

func TestSchoolMCPRequiresMCPToken(t *testing.T) {
	s, _, _, member, _ := openSchoolServer(t)

	if rec := mcpRequest(s, "", "tools/list", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("without token = %d, want 401", rec.Code)
	}

	homepage := "hp_not_mcp"
	if _, err := s.auth.CreateAPIToken(member.ID, "Homepage", auth.HashToken(homepage), auth.TokenKindHomepage, []string{auth.ScopeHomepageRead}, 0); err != nil {
		t.Fatal(err)
	}
	if rec := mcpRequest(s, homepage, "tools/list", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("homepage token on MCP = %d, want 403", rec.Code)
	}
}

func TestSchoolMCPReadAndCreate(t *testing.T) {
	s, _, admin, member, _ := openSchoolServer(t)
	token := "mcp_read_write"
	createMCPToken(t, s, member.ID, token, []string{auth.ScopeSchoolRead, auth.ScopeSchoolWrite})

	rec := mcpRequest(s, token, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize = %d (%s)", rec.Code, rec.Body.String())
	}
	var init mcp.Response
	_ = json.Unmarshal(rec.Body.Bytes(), &init)
	result, _ := init.Result.(map[string]any)
	if result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("initialize = %#v", result)
	}

	rec = mcpRequest(s, token, "tools/list", nil)
	var listResp mcp.Response
	_ = json.Unmarshal(rec.Body.Bytes(), &listResp)
	list, _ := listResp.Result.(map[string]any)
	tools, _ := list["tools"].([]any)
	if len(tools) < 5 {
		t.Fatalf("tools = %d, want the school tool set", len(tools))
	}

	// A member creates a card through MCP; it lands in the moderation queue.
	createdText := mcpText(t, mcpCall(s, token, "create_item", map[string]any{
		"kind": "card", "title": "F-16C", "summary": "Chasseur", "domain": "avions",
	}))
	var created school.Item
	if err := json.Unmarshal([]byte(createdText), &created); err != nil {
		t.Fatalf("created item: %v (%s)", err, createdText)
	}
	if created.Status != school.StatusPending || created.UID == "" {
		t.Fatalf("created item = %#v", created)
	}

	// The author sees their own pending item and can read it back.
	searchText := mcpText(t, mcpCall(s, token, "search_items", map[string]any{"kind": "card"}))
	var search struct {
		Count int           `json:"count"`
		Items []school.Item `json:"items"`
	}
	_ = json.Unmarshal([]byte(searchText), &search)
	if search.Count != 1 {
		t.Fatalf("author search = %d, want 1", search.Count)
	}
	itemText := mcpText(t, mcpCall(s, token, "get_item", map[string]any{"uid": created.UID}))
	var item school.Item
	_ = json.Unmarshal([]byte(itemText), &item)
	if item.Title != "F-16C" {
		t.Fatalf("get_item = %#v", item)
	}

	// Approve it as the administrator, then the leaderboard/progress tools work.
	if _, err := s.auth.ReviewSchoolItem(created.UID, admin.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.auth.SetSchoolProgress(member.ID, created.UID, school.ProgressCompleted, 100); err != nil {
		t.Fatal(err)
	}
	progressText := mcpText(t, mcpCall(s, token, "get_my_progress", nil))
	if !bytes.Contains([]byte(progressText), []byte(created.UID)) {
		t.Fatalf("progress does not contain the item: %s", progressText)
	}
	boardText := mcpText(t, mcpCall(s, token, "get_leaderboard", map[string]any{"limit": 5}))
	if !bytes.Contains([]byte(boardText), []byte("member")) {
		t.Fatalf("leaderboard = %s", boardText)
	}
}

func TestSchoolMCPWriteScope(t *testing.T) {
	s, _, _, member, _ := openSchoolServer(t)
	token := "mcp_read_only"
	createMCPToken(t, s, member.ID, token, []string{auth.ScopeSchoolRead})

	result := mcpCall(s, token, "create_item", map[string]any{"kind": "card", "title": "Nope"})
	if result["isError"] != true {
		t.Fatalf("create without school:write = %#v", result)
	}
	if text := mcpText(t, result); !bytes.Contains([]byte(text), []byte("school:write")) {
		t.Fatalf("error text = %s", text)
	}
}

func TestSchoolMCPStatsTools(t *testing.T) {
	s, database, _, member, _ := openSchoolServer(t)
	s.stats = stats.New(database, category.New(""))
	token := "mcp_stats"
	createMCPToken(t, s, member.ID, token, []string{auth.ScopeStatsRead})

	overview := mcpText(t, mcpCall(s, token, "server_overview", nil))
	if !bytes.Contains([]byte(overview), []byte("missions")) {
		t.Fatalf("overview = %s", overview)
	}
	flights := mcpText(t, mcpCall(s, token, "recent_flights", map[string]any{"limit": 5}))
	if !bytes.Contains([]byte(flights), []byte("flights")) {
		t.Fatalf("flights = %s", flights)
	}

	// A stats-only token cannot write school content.
	result := mcpCall(s, token, "create_item", map[string]any{"kind": "card", "title": "Nope"})
	if result["isError"] != true {
		t.Fatalf("stats token created content: %#v", result)
	}

	// A school-only token cannot read statistics.
	schoolToken := "mcp_school_only"
	createMCPToken(t, s, member.ID, schoolToken, []string{auth.ScopeSchoolRead})
	result = mcpCall(s, schoolToken, "recent_flights", map[string]any{})
	if result["isError"] != true {
		t.Fatalf("school token read stats: %#v", result)
	}
}

func TestSchoolMCPQuizHidesAnswers(t *testing.T) {
	s, _, admin, member, other := openSchoolServer(t)
	token := "mcp_reader"
	createMCPToken(t, s, other.ID, token, []string{auth.ScopeSchoolRead})

	quiz, err := s.auth.CreateSchoolItem(member.ID, school.Item{
		Kind: school.KindQuiz, Title: "Quiz",
		Questions: []school.Question{
			{Prompt: "F-16 ?", Choices: []string{"US", "RU"}, CorrectIndex: school.Index(0)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.auth.ReviewSchoolItem(quiz.UID, admin.ID, true, ""); err != nil {
		t.Fatal(err)
	}

	text := mcpText(t, mcpCall(s, token, "get_item", map[string]any{"uid": quiz.UID}))
	if bytes.Contains([]byte(text), []byte("correctIndex")) || bytes.Contains([]byte(text), []byte("explanation")) {
		t.Fatalf("MCP quiz leaks answers: %s", text)
	}
}
