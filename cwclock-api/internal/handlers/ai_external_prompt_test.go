package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cwclock-api/internal/middleware"
	"cwclock-api/internal/models"
)

type fakePromptKeys struct {
	user string
	ttl  time.Duration
}

func (f *fakePromptKeys) RenewPromptKey(_ context.Context, userID string, ttl time.Duration) (models.ApiKey, string, error) {
	f.user, f.ttl = userID, ttl
	expiresAt := time.Now().Add(ttl)
	return models.ApiKey{ID: "k1", UserID: userID, Description: models.PromptKeyName, ExpiresAt: &expiresAt}, "secret", nil
}

func promptRequest(query string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/v1/ai/prompt-template"+query, nil)
	return r.WithContext(middleware.WithUserID(r.Context(), "u1"))
}

func TestPromptTemplate(t *testing.T) {
	keys := &fakePromptKeys{}
	h := (&AIHandler{}).WithExternalPrompt(keys, "https://api.example.com/")
	w := httptest.NewRecorder()
	h.PromptTemplate(w, promptRequest("?lng=ar"))
	var got externalPromptResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if got.Lng != "en" || got.KeyID != "k1" || got.KeyName != "cwclock-mcp-prompt" || got.ExpiresAt == nil {
		t.Errorf("unexpected answer: %s", w.Body.String())
	}
	if !strings.Contains(got.Prompt, "'https://api.example.com/v1/ai/mcp'") || !strings.Contains(got.Prompt, "X-Api-Key: secret'") {
		t.Errorf("the prompt lacks the URL or the key: %s", got.Prompt)
	}
	if keys.user != "u1" || keys.ttl != 24*time.Hour {
		t.Errorf("renewed for %q, %s", keys.user, keys.ttl)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("the answer holds a key: it must not be stored")
	}
}

// The answer holds a key in clear: an API key can't get it, hence neither the
// chat's tool nor MCP, which call the API with an ai-agent-* key.
func TestPromptTemplateRefusesAnAPIKey(t *testing.T) {
	keys := &fakePromptKeys{}
	h := (&AIHandler{}).WithExternalPrompt(keys, "https://api.example.com")
	r := promptRequest("")
	r.Header.Set("X-Api-Key", "key")
	w := httptest.NewRecorder()
	h.PromptTemplate(w, r)
	if w.Code != http.StatusForbidden || keys.user != "" {
		t.Errorf("%d %s; want 403 and no key", w.Code, w.Body.String())
	}
}

func TestApiKeyCreateRefusesTheExternalPromptName(t *testing.T) {
	for _, name := range []string{"cwclock-mcp-prompt", " CWCLOCK-MCP-Prompt "} {
		w := httptest.NewRecorder()
		NewApiKeyHandler(nil, nil).Create(w, httptest.NewRequest(http.MethodPost, "/v1/users/me/api-keys",
			strings.NewReader(`{"description":"`+name+`"}`)))
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), CodeApiKeyReservedPromptName) {
			t.Errorf("Create(%q) = %d %s; want 409", name, w.Code, w.Body.String())
		}
	}
}
