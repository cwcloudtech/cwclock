package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"cwclock-api/internal/middleware"
	"cwclock-api/internal/models"
	"cwclock-api/internal/store"
	"cwclock-api/internal/utils"
)

// webCLITokenTTL is the lifetime of a Web CLI terminal's API key: two hours,
// the same ceiling the modal enforces by revoking the key when it closes.
const webCLITokenTTL = 2 * time.Hour

// apiKeyStore is what the API-key endpoints need from *store.ApiKeyStore.
type apiKeyStore interface {
	ListByUser(ctx context.Context, userID string) ([]models.ApiKey, error)
	Create(ctx context.Context, userID, description string, expiresAt *time.Time) (models.ApiKey, string, error)
	CreateWebCLIKey(ctx context.Context, userID string, ttl time.Duration) (models.ApiKey, string, error)
	Delete(ctx context.Context, userID, id string) error
}

type ApiKeyHandler struct {
	auditor
	keys apiKeyStore
}

func NewApiKeyHandler(keys apiKeyStore, audit *store.AuditStore) *ApiKeyHandler {
	return &ApiKeyHandler{auditor: newAuditor(audit), keys: keys}
}

// List returns the connected user's own API keys - this is self-service,
// there is no admin view over other users' keys. The assistant's ai-agent-*
// tool keys are listed too, and Delete revokes one like any other key, even
// mid-prompt (the assistant's next tool call then gets a 401).
func (h *ApiKeyHandler) List(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromContext(r.Context())

	keys, err := h.keys.ListByUser(r.Context(), userID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

type apiKeyPayload struct {
	Description string  `json:"description"`
	ExpiresAt   *string `json:"expiresAt"`
}

func (h *ApiKeyHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromContext(r.Context())

	var p apiKeyPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body", CodeInvalidRequestBody)
		return
	}
	if utils.IsBlank(p.Description) {
		writeError(w, http.StatusBadRequest, "Please add a description", CodeApiKeyDescription)
		return
	}
	// The ai-agent- prefix is reserved for the assistant's own short-lived tool
	// keys, which are purged once expired: a user key carrying it could be swept
	// away.
	if models.IsAIToolKey(strings.TrimSpace(p.Description)) {
		writeError(w, http.StatusBadRequest, "This description prefix is reserved", CodeApiKeyReservedPrefix)
		return
	}

	if models.IsPromptKeyName(p.Description) {
		writeError(w, http.StatusConflict, "The name "+models.PromptKeyName+" is reserved for the AI prompt's key", CodeApiKeyReservedPromptName)
		return
	}

	// The web-cli- prefix is reserved for the Web CLI terminal's own
	// short-lived keys, which are purged once expired: a user key carrying it
	// could be swept away (same reason as the ai-agent- prefix above).
	if models.IsWebCLIKey(strings.TrimSpace(p.Description)) {
		writeError(w, http.StatusBadRequest, "This description prefix is reserved", CodeApiKeyReservedPrefix)
		return
	}

	var expiresAt *time.Time
	if p.ExpiresAt != nil && utils.IsNotBlank(*p.ExpiresAt) {
		t, err := time.Parse(time.RFC3339, *p.ExpiresAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid expiration date", CodeInvalidExpiration)
			return
		}
		expiresAt = &t
	}

	key, token, err := h.keys.Create(r.Context(), userID, p.Description, expiresAt)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// An API key authenticates as its owner on every endpoint, so minting and
	// revoking one is a credential change. The token itself is never in the
	// detail - only its description, which is what identifies it in the UI.
	h.record(r, models.AuditApiKeyCreated, models.AuditSubjectApiKey, key.ID,
		map[string]any{"description": key.Description})
	writeJSON(w, http.StatusCreated, models.ApiKeyCreated{
		ID:          key.ID,
		Description: key.Description,
		ExpiresAt:   key.ExpiresAt,
		CreatedAt:   key.CreatedAt,
		Token:       token,
	})
}

// terminalTokenResponse is what the Web CLI terminal gets: the key's id (so the
// modal can revoke it on close) and the plaintext token the WASM CLI
// authenticates with (X-Api-Key), plus how long it lasts.
type terminalTokenResponse struct {
	ID        string `json:"id"`
	Token     string `json:"token"`
	ExpiresIn int    `json:"expiresIn"`
}

// TerminalToken mints a short-lived (2h) API key for a Web CLI terminal of the
// interface and returns its plaintext once. Like the external prompt's key, it
// answers a working credential in clear, so it takes a signed-in session only:
// an API key can't mint another one (an X-Api-Key request is refused), which
// also means a non-interactive caller - with no modal to revoke it on close -
// can't open one. The modal revokes the key through the normal Delete when it
// closes; a leftover one is bounded by the 2h expiry and purged on the next open.
func (h *ApiKeyHandler) TerminalToken(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromContext(r.Context())
	if utils.IsNotBlank(r.Header.Get("X-Api-Key")) {
		writeError(w, http.StatusForbidden, "This action requires a signed-in session, not an API key", CodeSessionRequired)
		return
	}

	key, token, err := h.keys.CreateWebCLIKey(r.Context(), userID, webCLITokenTTL)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditApiKeyCreated, models.AuditSubjectApiKey, key.ID,
		map[string]any{"description": key.Description})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, terminalTokenResponse{ID: key.ID, Token: token, ExpiresIn: int(webCLITokenTTL.Seconds())})
}

func (h *ApiKeyHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromContext(r.Context())
	id := chi.URLParam(r, "id")

	if err := h.keys.Delete(r.Context(), userID, id); err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditApiKeyDeleted, models.AuditSubjectApiKey, id, nil)
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}
