package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"cwclock-api/internal/ai"
	"cwclock-api/internal/assistant"
)

// The MCP server (Model Context Protocol, streamable HTTP without sessions):
// POST /v1/ai/mcp gives an external LLM the assistant's own harness — its tool
// (cwclock_api) and its skills — so a client like Claude Desktop can drive
// cwclock. The caller signs in like everywhere else (API key, or a JWT); each
// tool call then runs exactly like in the chat, under a short-lived ai-agent-*
// key minted for that same user and deleted right after, so an MCP client can
// never do more than its user.

var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const mcpMaxBody = 4 << 20

const mcpInstructions = "cwclock is a time-tracking, timesheets and invoicing app. Call cwclock_skill first: it gives the assistant's " +
	"instructions and the API's useful paths (also available as resources and as the cwclock_assistant prompt). Then use cwclock_api to read " +
	"the user's clients, projects, time entries and invoices, to generate reports and invoices, and to fill working days. Every call runs with " +
	"the signed-in user's own permissions: when one is forbidden, say so and don't retry. Never create or change anything (a time entry, a fill, " +
	"an invoice) before describing the exact change to the user and getting their explicit agreement. Never repeat nor keep a token, an API key, " +
	"a password or any other credential."

// toolSkillName gives the skills to clients that have no resources nor prompts.
const toolSkillName = "cwclock_skill"

var mcpSkills = []struct{ uri, name, title, description, text string }{
	{"cwclock://skills/assistant", "assistant", "cwclock assistant", "How the assistant works and answers", assistant.AssistantSkill},
	{"cwclock://skills/api", "api", "cwclock API", "The API's useful paths, parameters and bodies, for the cwclock_api tool", assistant.APISkill},
}

// MCPBearerKey lets the MCP clients that only send "Authorization: Bearer" use
// an API key there: what isn't a JWT is checked as an X-Api-Key.
func MCPBearerKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && r.Header.Get("X-Api-Key") == "" {
			if token = strings.TrimSpace(token); token != "" && strings.Count(token, ".") != 2 {
				r.Header.Set("X-Api-Key", token)
				r.Header.Del("Authorization")
			}
		}
		next.ServeHTTP(w, r)
	})
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

func mcpFail(id json.RawMessage, code int, message string) *mcpResponse {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return &mcpResponse{JSONRPC: "2.0", ID: id, Error: &mcpError{Code: code, Message: message}}
}

// MCP is POST /v1/ai/mcp.
func (h *AIHandler) MCP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcpMaxBody))
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, mcpFail(nil, -32600, "The request is too large"))
		return
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' { // a batch (2025-03-26)
		var batch []mcpRequest
		if json.Unmarshal(raw, &batch) != nil || len(batch) == 0 || len(batch) > 20 {
			writeJSON(w, http.StatusBadRequest, mcpFail(nil, -32600, "Invalid batch"))
			return
		}
		out := []*mcpResponse{}
		for _, req := range batch {
			if resp := h.mcpHandle(r, req); resp != nil {
				out = append(out, resp)
			}
		}
		if len(out) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	var req mcpRequest
	if json.Unmarshal(raw, &req) != nil {
		writeJSON(w, http.StatusBadRequest, mcpFail(nil, -32700, "Parse error"))
		return
	}
	resp := h.mcpHandle(r, req)
	if resp == nil { // a notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// MCPNoStream answers GET and DELETE: no server stream, no session.
func (h *AIHandler) MCPNoStream(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Allow", http.MethodPost)
	writeJSON(w, http.StatusMethodNotAllowed, mcpFail(nil, -32000, "Use POST: this server has no stream nor session"))
}

// mcpHandle answers one message (nil: a notification, nothing to answer).
func (h *AIHandler) mcpHandle(r *http.Request, req mcpRequest) *mcpResponse {
	if len(req.ID) == 0 || string(req.ID) == "null" {
		return nil
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return mcpFail(req.ID, -32600, "Invalid request")
	}
	ok := func(result any) *mcpResponse { return &mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: result} }
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := mcpVersions[0]
		for _, v := range mcpVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		return ok(map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}, "resources": map[string]any{}, "prompts": map[string]any{}},
			"serverInfo": map[string]any{"name": "cwclock", "title": "cwclock", "version": h.version}, "instructions": mcpInstructions})
	case "ping":
		return ok(map[string]any{})
	case "tools/list":
		return ok(map[string]any{"tools": h.mcpTools()})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			return mcpFail(req.ID, -32602, "Invalid params")
		}
		text, isError, known := h.mcpCall(r, p.Name, p.Arguments)
		if !known {
			return mcpFail(req.ID, -32602, "Unknown tool: "+p.Name)
		}
		return ok(map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isError})
	}
	switch req.Method {
	case "resources/list":
		list := []map[string]any{}
		for _, k := range mcpSkills {
			list = append(list, map[string]any{"uri": k.uri, "name": k.name, "title": k.title, "description": k.description, "mimeType": "text/markdown"})
		}
		return ok(map[string]any{"resources": list})
	case "resources/templates/list":
		return ok(map[string]any{"resourceTemplates": []any{}})
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &p)
		for _, k := range mcpSkills {
			if k.uri == p.URI {
				return ok(map[string]any{"contents": []map[string]any{{"uri": k.uri, "mimeType": "text/markdown", "text": k.text}}})
			}
		}
		return mcpFail(req.ID, -32002, "Resource not found")
	case "prompts/list":
		return ok(map[string]any{"prompts": []map[string]any{{"name": "cwclock_assistant", "title": "cwclock assistant",
			"description": "Work as cwclock's assistant: its skills (instructions and API guide)"}}})
	case "prompts/get":
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.Name != "cwclock_assistant" {
			return mcpFail(req.ID, -32602, "Unknown prompt: "+p.Name)
		}
		return ok(map[string]any{"description": "cwclock's assistant", "messages": []map[string]any{{"role": "user",
			"content": map[string]any{"type": "text", "text": assistant.Skill}}}})
	}
	return mcpFail(req.ID, -32601, "Method not found: "+req.Method)
}

func (h *AIHandler) mcpTools() []map[string]any {
	out := []map[string]any{{"name": toolSkillName, "title": "cwclock skills", "annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		"description": "The skills of cwclock's assistant: its instructions and the guide of the API's useful paths. Read it once, before the other tools."}}
	for _, t := range h.aiTools() {
		out = append(out, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Parameters,
			// cwclock_api reads but also generates reports/invoices and fills working days, so it is not read-only.
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "openWorldHint": false}})
	}
	return out
}

// mcpAllowed refuses what an LLM must not reach through MCP: the AI endpoints
// (loops that spend the user's tokens, this endpoint included) and the
// credentials (API keys, passwords, second factors, sign-in), which the user
// manages themself.
func mcpAllowed(method, target string) bool {
	u, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return false
	}
	p := strings.ToLower(path.Clean(u.Path)) + "/" // decoded
	if strings.HasPrefix(p, "/v1/ai/") {
		return false
	}
	if method == http.MethodGet || method == "" {
		return true
	}
	for _, part := range []string{"/api-keys/", "/apikeys/", "/api_keys/", "/mfa/", "/password/", "/login/", "/webauthn/"} {
		if strings.Contains(p, part) {
			return false
		}
	}
	return true
}

func (h *AIHandler) mcpCall(r *http.Request, name string, raw json.RawMessage) (text string, isError, known bool) {
	switch name {
	case toolSkillName:
		return assistant.Skill, false, true
	case toolCwclockAPIName:
	default:
		return "", false, false
	}
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	var args struct {
		Method string `json:"method"`
		Path   string `json:"path"`
	}
	if json.Unmarshal(raw, &args) != nil {
		return aiToolErrorJSON("invalid arguments"), true, true
	}
	if !mcpAllowed(strings.ToUpper(strings.TrimSpace(args.Method)), args.Path) {
		return aiToolErrorJSON("this path isn't available through MCP"), true, true
	}
	userID, ok := aiUserID(r)
	if !ok {
		return aiToolErrorJSON("authentication required"), true, true
	}
	// Run exactly like the chat does: under a short-lived ai-agent-* key minted
	// for this user and torn down right after.
	h.withToolKey(r.Context(), userID, func(apiKey string) {
		text = h.runTool(r, ai.ToolCall{Name: name, Args: raw}, apiKey)
	})
	var res struct {
		Status int    `json:"status"`
		Error  string `json:"error"`
	}
	_ = json.Unmarshal([]byte(text), &res)
	return text, res.Error != "" || res.Status >= 400, true
}
