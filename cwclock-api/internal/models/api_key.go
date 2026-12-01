package models

import (
	"strings"
	"time"
)

// ApiKey lets a user authenticate scripts via the X-Api-Key header instead
// of a JWT. KeyHash is the sha256 of the plaintext token; the plaintext is
// only ever returned once, at creation time (see ApiKeyCreated).
type ApiKey struct {
	ID          string     `json:"id"`
	UserID      string     `json:"userId"`
	KeyHash     string     `json:"-"`
	Description string     `json:"description"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// ApiKeyCreated is returned only from the create endpoint: it's the only
// time the plaintext Token is ever available.
type ApiKeyCreated struct {
	ID          string     `json:"id"`
	Description string     `json:"description"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	Token       string     `json:"token"`
}

// AIToolKeyPrefix names the short-lived API keys the AI assistant mints for
// itself, one per chat prompt, so its cwclock_api tool authenticates with a
// dedicated, revocable credential instead of the caller's own JWT/API key. The
// prefix is reserved: such keys are hidden from every API-key listing, a user
// cannot create a key whose description carries it, and an expired one is
// purged the next time the assistant mints a key for the same user.
const AIToolKeyPrefix = "ai-agent-"

// IsAIToolKey reports whether description names one of the assistant's own
// short-lived tool keys.
func IsAIToolKey(description string) bool {
	return len(description) >= len(AIToolKeyPrefix) &&
		strings.EqualFold(description[:len(AIToolKeyPrefix)], AIToolKeyPrefix)
}

// VisibleApiKeys drops the assistant's own tool keys from a listing: they are
// an implementation detail of one chat prompt, never something to manage.
func VisibleApiKeys(keys []ApiKey) []ApiKey {
	visible := make([]ApiKey, 0, len(keys))
	for _, k := range keys {
		if !IsAIToolKey(k.Description) {
			visible = append(visible, k)
		}
	}
	return visible
}
