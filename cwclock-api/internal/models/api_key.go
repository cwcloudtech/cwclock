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
// prefix is reserved: a user cannot create a key whose description carries it,
// and an expired one is purged the next time the assistant mints a key for the
// same user. Such keys are listed like any other (transparency), so the user can
// see and revoke one, even while the assistant is still answering.
const AIToolKeyPrefix = "ai-agent-"

// PromptKeyName names the key of the external prompt (GET /v1/ai/prompt-template).
// It is reserved: opening a new prompt expires the previous key of this name.
const PromptKeyName = "cwclock-mcp-prompt"

// WebCLIKeyPrefix names the short-lived API keys minted for the Web CLI
// terminal of the interface (the cwclock CLI compiled to WebAssembly). Each
// open terminal gets its own 2-hour key, revoked when the modal closes; the
// prefix is reserved (a user cannot create a key carrying it) so a leftover
// one, left behind by a failed revocation, is purged the next time a terminal
// is opened.
const WebCLIKeyPrefix = "web-cli-"

// IsWebCLIKey reports whether description names one of the Web CLI terminal's
// own short-lived keys.
func IsWebCLIKey(description string) bool {
	return len(description) >= len(WebCLIKeyPrefix) &&
		strings.EqualFold(description[:len(WebCLIKeyPrefix)], WebCLIKeyPrefix)
}

// IsPromptKeyName reports whether description is the reserved PromptKeyName.
func IsPromptKeyName(description string) bool {
	return strings.EqualFold(strings.TrimSpace(description), PromptKeyName)
}

// IsAIToolKey reports whether description names one of the assistant's own
// short-lived tool keys.
func IsAIToolKey(description string) bool {
	return len(description) >= len(AIToolKeyPrefix) &&
		strings.EqualFold(description[:len(AIToolKeyPrefix)], AIToolKeyPrefix)
}
