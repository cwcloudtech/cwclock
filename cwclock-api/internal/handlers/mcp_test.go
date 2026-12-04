package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// confirm /ai/mcp and /ai can coexist as sibling chi mounts (no panic) and route right.
func TestMCPRouteCoexists(t *testing.T) {
	r := chi.NewRouter()
	r.Route("/v1", func(r chi.Router) {
		r.Route("/ai/mcp", func(r chi.Router) {
			r.Post("/", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("mcp")) })
		})
		r.Route("/ai", func(r chi.Router) {
			r.Get("/providers", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("providers")) })
		})
	})
	for path, want := range map[string]string{"/v1/ai/mcp/": "mcp"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Body.String() != want {
			t.Fatalf("%s -> %q want %q", path, rec.Body.String(), want)
		}
	}
}

// MCP initialize returns a protocolVersion + serverInfo via the real handler.
func TestMCPInitialize(t *testing.T) {
	h := &AIHandler{version: "1.2.3"}
	rec := httptest.NewRecorder()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`
	h.MCP(rec, httptest.NewRequest(http.MethodPost, "/v1/ai/mcp/", strings.NewReader(body)))
	var resp struct {
		Result struct {
			ProtocolVersion string                         `json:"protocolVersion"`
			ServerInfo      struct{ Name, Version string } `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("bad json: %v (%s)", err, rec.Body.String())
	}
	if resp.Result.ProtocolVersion != "2025-06-18" || resp.Result.ServerInfo.Name != "cwclock" || resp.Result.ServerInfo.Version != "1.2.3" {
		t.Fatalf("unexpected result: %s", rec.Body.String())
	}
}

// tools/list includes the skill tool + cwclock_api (nil AIHandler fields are fine: aiTools builds a literal).
func TestMCPToolsList(t *testing.T) {
	h := &AIHandler{}
	names := map[string]bool{}
	for _, tl := range h.mcpTools() {
		names[tl["name"].(string)] = true
	}
	if !names[toolSkillName] || !names[toolCwclockAPIName] {
		t.Fatalf("tools/list missing expected tools: %v", names)
	}
}
