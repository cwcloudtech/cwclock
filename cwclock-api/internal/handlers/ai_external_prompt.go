package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"cwclock-api/internal/assistant"
	"cwclock-api/internal/middleware"
	"cwclock-api/internal/models"
	"cwclock-api/internal/utils"
)

// externalPromptTTL is the lifetime of the external prompt's API key.
const externalPromptTTL = 24 * time.Hour

// promptKeyStore is what the external prompt needs from *store.ApiKeyStore.
type promptKeyStore interface {
	RenewPromptKey(ctx context.Context, userID string, ttl time.Duration) (models.ApiKey, string, error)
}

// WithExternalPrompt wires the store of the external prompt's key and the
// public URL of the API, the one an external LLM calls.
func (h *AIHandler) WithExternalPrompt(keys promptKeyStore, publicURL string) *AIHandler {
	h.promptKeys = keys
	h.publicURL = strings.TrimRight(publicURL, "/")
	return h
}

type externalPromptResponse struct {
	Lng       string     `json:"lng"`
	Prompt    string     `json:"prompt"`
	KeyID     string     `json:"keyId"`
	KeyName   string     `json:"keyName"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// PromptTemplate is GET /v1/ai/prompt-template?lng=fr: the beginning of a
// prompt that lets any chat use CWClock through the MCP server, with a new
// 24-hour API key of the caller. The previous prompt's key expires at once.
//
// It answers a working key in clear, so it takes a session only: an API key
// can't mint another one, and the assistant's tool (chat and MCP), which only
// sends its ai-agent-* key, can't read it whatever path it is given.
func (h *AIHandler) PromptTemplate(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromContext(r.Context())
	// Auth takes the API key first whenever this header is there
	if utils.IsNotBlank(r.Header.Get("X-Api-Key")) {
		writeError(w, http.StatusForbidden, "This action requires a signed-in session, not an API key", CodeSessionRequired)
		return
	}
	key, token, err := h.promptKeys.RenewPromptKey(r.Context(), userID, externalPromptTTL)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditApiKeyCreated, models.AuditSubjectApiKey, key.ID,
		map[string]any{"description": models.PromptKeyName})
	lng := assistant.PromptLanguage(r.URL.Query().Get("lng"))
	prompt, err := assistant.ExternalPrompt(lng, h.publicURL+"/v1/ai/mcp", token)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, externalPromptResponse{Lng: lng, Prompt: prompt, KeyID: key.ID, KeyName: key.Description, ExpiresAt: key.ExpiresAt})
}
