package handlers

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"math/big"
	"time"

	"cwclock-api/internal/models"
	"cwclock-api/internal/store"
)

// The assistant's tool credential. The cwclock_api tool calls this very API as the
// signed-in user; it used to do so by forwarding the caller's own credential (the
// session JWT or their X-Api-Key) into every tool call. Now each prompt mints a
// dedicated, short-lived API key for the caller, the tool authenticates with that
// key alone (X-Api-Key), and the key is deleted as soon as the answer is settled —
// success, provider error or panic alike. If the deletion fails the key simply
// expires; the next mint for the same user purges such expired leftovers. The key
// is visible in the user's API-key list, and they may revoke it at any time — even
// mid-prompt: the tool's next call then gets a 401 and tells the model to stop.

const (
	// aiToolKeySuffixLen / aiToolKeyAlphabet shape the random part of the key's
	// name: ai-agent- + 6 chars of [a-z0-9].
	aiToolKeySuffixLen = 6
	aiToolKeyAlphabet  = "abcdefghijklmnopqrstuvwxyz0123456789"
	// aiToolKeyCleanupTimeout bounds the deletion/purge, which run on a context
	// detached from the request (a client that hung up must not leave a live key).
	aiToolKeyCleanupTimeout = 5 * time.Second
)

// aiToolKeyStore is what minting a tool key needs from the API-key store (a narrow
// interface so the flow is testable without a database).
type aiToolKeyStore interface {
	Create(ctx context.Context, userID, description string, expiresAt *time.Time) (models.ApiKey, string, error)
	Delete(ctx context.Context, userID, id string) error
	PurgeExpiredByPrefix(ctx context.Context, userID, prefix string) (int64, error)
}

// WithToolKeys wires the API-key store the assistant mints its per-prompt tool
// key in, and that key's lifetime (CWCLOCK_AI_TOOL_KEY_TTL_HOURS). Without it the
// tool runs with no credential at all (fail closed — every call is a 401).
func (h *AIHandler) WithToolKeys(keys aiToolKeyStore, ttl time.Duration) *AIHandler {
	h.toolKeys = keys
	h.toolKeyTTL = ttl
	return h
}

// aiToolKeyName returns ai-agent- followed by 6 crypto-random [a-z0-9] chars.
func aiToolKeyName() (string, error) {
	suffix := make([]byte, aiToolKeySuffixLen)
	max := big.NewInt(int64(len(aiToolKeyAlphabet)))
	for i := range suffix {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		suffix[i] = aiToolKeyAlphabet[n.Int64()]
	}
	return models.AIToolKeyPrefix + string(suffix), nil
}

// withToolKey mints the caller's tool key, runs fn with its plaintext token, then
// deletes the key — whatever fn does, panic included (the delete is deferred). If
// minting fails fn gets "" and the tool calls go out unauthenticated (401, relayed
// to the model as data): the caller's own credential is never a fallback.
func (h *AIHandler) withToolKey(ctx context.Context, userID string, fn func(apiKey string)) {
	if h.toolKeys == nil || userID == "" {
		fn("")
		return
	}

	// Sweep this user's expired ai-agent-* leftovers (a delete that failed earlier).
	// Best-effort: a failed purge never blocks the prompt.
	if purged, err := h.toolKeys.PurgeExpiredByPrefix(ctx, userID, models.AIToolKeyPrefix); err != nil {
		slog.Warn("ai: could not purge expired tool keys", "err", err)
	} else if purged > 0 {
		slog.Info("ai: purged expired tool keys", "count", purged)
	}

	name, err := aiToolKeyName()
	if err != nil {
		slog.Error("ai: could not name the tool key", "err", err)
		fn("")
		return
	}
	ttl := h.toolKeyTTL
	if ttl <= 0 {
		ttl = time.Duration(defaultAIToolKeyTTLHours) * time.Hour
	}
	expiresAt := time.Now().Add(ttl)
	key, token, err := h.toolKeys.Create(ctx, userID, name, &expiresAt)
	if err != nil {
		slog.Error("ai: could not mint the tool key", "err", err)
		fn("")
		return
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), aiToolKeyCleanupTimeout)
		defer cancel()
		err := h.toolKeys.Delete(cleanup, userID, key.ID)
		switch {
		case err == nil:
		case errors.Is(err, store.ErrNotFound):
			// The user revoked it from the API-keys screen mid-prompt: nothing to do.
			slog.Debug("ai: tool key already deleted")
		default:
			slog.Warn("ai: could not delete the tool key, it will expire", "err", err, "expiresAt", expiresAt)
		}
	}()
	fn(token)
}

// defaultAIToolKeyTTLHours mirrors config's default, used if the handler was wired
// with a non-positive TTL.
const defaultAIToolKeyTTLHours = 2
