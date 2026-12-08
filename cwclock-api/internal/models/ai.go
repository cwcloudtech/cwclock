package models

import (
	"strings"
	"time"
)

// The AI assistant (ai-instruct-132): a user's connections to a language model, the
// catalogue of providers behind them, and the conversations they have through them.
// The design mirrors the strong-fish / uprodit AI feature; the storage is JSONB
// (see V12). user_id is cwclock's UUID (string), dates are RFC3339 time.Time like
// the rest of the models.

// The wire formats a provider can speak. What differs between OpenAI, Mistral,
// DeepSeek and OpenRouter is the address, not the protocol - only Claude, Gemini
// and CWCloud need a format of their own.
const (
	AIFormatOpenAI    = "openai"
	AIFormatAnthropic = "anthropic"
	AIFormatGemini    = "gemini"
	// AIFormatCWCloud is CWCloud's CWAI prompt API (POST /v1/ai/prompt): its own
	// request shape, client-side tools included, so it runs the same agent loop.
	AIFormatCWCloud = "cwcloud"
	// AIFormatLiteLLMOIDC is an AI gateway (typically LiteLLM) behind an OIDC
	// authorization server: a Bearer access token obtained by the client
	// credentials grant with a private_key_jwt assertion (RFC 7523), then the
	// OpenAI or the Anthropic wire format depending on the connection's Standard.
	// It is also the provider's catalogue name.
	AIFormatLiteLLMOIDC = "litellm-oidc-pkjwt"
	// AIFormatLiteLLM is the same gateway without the OIDC authentication
	// (global/ai-instruct-4): the OpenAI or the Anthropic wire format depending on
	// the connection's standard, an optional API key sent as Bearer. It is also
	// the provider's catalogue name.
	AIFormatLiteLLM = "litellm"
)

// The API flavours a LiteLLM gateway (with or without OIDC) may speak.
const (
	AIStandardOpenAI    = "openai"
	AIStandardAnthropic = "anthropic"
)

// IsValidAIStandard reports whether standard is one a gateway may be asked in.
func IsValidAIStandard(standard string) bool {
	return standard == AIStandardOpenAI || standard == AIStandardAnthropic
}

// AIConnectionLiteLLM is the non-secret part of a plain litellm connection
// (global/ai-instruct-4). Its optional API key is the connection's Token.
type AIConnectionLiteLLM struct {
	// Standard is openai | anthropic: which wire format the gateway is asked in.
	Standard string `json:"standard"`
}

// AIConnectionOIDC is the non-secret part of a litellm-oidc-pkjwt connection.
// The secrets (credentials, P12 password) live on AIConnection, write-only.
type AIConnectionOIDC struct {
	// Standard is openai | anthropic: which wire format the gateway is asked in.
	Standard string `json:"standard"`
	// TokenURL is the OIDC token endpoint, also the assertion audience. Optional:
	// empty sends the signed JWT directly as Bearer (aud = the base URL).
	TokenURL string `json:"tokenUrl"`
	// ClientID / KeyID may be blank when the credentials JSON carries them.
	ClientID string `json:"clientId"`
	KeyID    string `json:"keyId"`
	// Scopes is space or comma separated; blank sends no scope.
	Scopes string `json:"scopes"`
	// CredentialsKind is what the stored credentials were detected as
	// (json | p12 | pem), for the form's hint.
	CredentialsKind string `json:"credentialsKind"`
}

// AIHeader is one extra HTTP header of a connection. Value is write-only (it may
// be a secret): never sent back, HasValue is what a client sees.
type AIHeader struct {
	Name     string `json:"name"`
	Value    string `json:"-"`
	HasValue bool   `json:"hasValue"`
}

// Roles on a connection. Two, not three: there is no reading a connection without
// spending it.
const (
	AIRoleOwner = "owner"
	AIRoleUser  = "user"
)

// IsValidAIRole reports whether role is one an owner may grant (owner is implicit).
func IsValidAIRole(role string) bool { return role == AIRoleUser }

// CanUseAI reports whether role may ask the model.
func CanUseAI(role string) bool { return role == AIRoleOwner || role == AIRoleUser }

// DefaultMaxTokens is how long an answer may run when a connection carries no
// ceiling of its own.
const DefaultMaxTokens = 4096

// MaxMaxTokens is the largest ceiling the form and the API will accept, so a
// slipped digit cannot turn one question into a bill.
const MaxMaxTokens = 32000

// AIProvider is one row of the provider catalogue: where a provider lives, how to
// talk to it, and what it serves. Data rather than code.
type AIProvider struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// Format is the wire protocol; not surfaced to clients (it is not theirs to set).
	Format string `json:"-"`
	// BaseURL and DefaultModel are a starting point offered to the user, never
	// imposed. The wire keys are defaultUrl / defaultModel (the shape the UI reads).
	BaseURL      string   `json:"defaultUrl"`
	DefaultModel string   `json:"defaultModel"`
	Models       []string `json:"models"`
	// KeyHint is what this provider's key looks like, for the form's placeholder.
	KeyHint string `json:"keyHint"`
}

// AIConnection is one account's access to a model.
type AIConnection struct {
	ID string `json:"id"`
	// OwnerID is whose connection it is (users.id).
	OwnerID string `json:"ownerId"`
	// Name is what the user calls it; blank falls back to the provider on screen.
	Name     string `json:"name"`
	Provider string `json:"provider"`
	// Format is the provider's wire protocol, read from the catalogue only when a
	// connection is about to be spent. Never on the wire.
	Format  string `json:"-"`
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
	// MaxTokens caps one answer; zero means the deployment default.
	MaxTokens int `json:"maxTokens"`
	// Token is write-only: set through the form, never sent back.
	Token string `json:"-"`
	// HasToken is what a client renders instead - whether a key is stored.
	HasToken bool `json:"hasToken"`
	// OIDC is set on litellm-oidc-pkjwt connections only.
	OIDC *AIConnectionOIDC `json:"oidc,omitempty"`
	// LiteLLM is set on plain litellm connections only.
	LiteLLM *AIConnectionLiteLLM `json:"litellm,omitempty"`
	// Credentials (a P12 bundle in base64 or a credentials JSON) and P12Password
	// are write-only secrets, like Token; the Has* flags are what clients see.
	Credentials    string `json:"-"`
	HasCredentials bool   `json:"hasCredentials"`
	P12Password    string `json:"-"`
	HasP12Password bool   `json:"hasP12Password"`
	// Headers are optional extra HTTP headers sent with every request to the
	// model API (global/ai-instruct-2). Their values may be secrets: write-only
	// like Token, clients read the names and a hasValue flag.
	Headers []AIHeader `json:"headers,omitempty"`
	// Role is the caller's own role on this connection (owner | user).
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Configured reports whether this connection has enough to attempt a call - a shape
// check, not a reachability one.
func (c AIConnection) Configured() bool {
	if c.IsOIDC() {
		// The token URL is optional (the signed JWT is then the Bearer).
		return strings.TrimSpace(c.BaseURL) != "" && c.OIDC != nil && strings.TrimSpace(c.Credentials) != ""
	}
	if c.IsLiteLLM() {
		// The API key is optional (a gateway may need none, or take it in a header).
		return strings.TrimSpace(c.BaseURL) != "" && strings.TrimSpace(c.Model) != ""
	}
	return strings.TrimSpace(c.Provider) != "" &&
		strings.TrimSpace(c.BaseURL) != "" &&
		strings.TrimSpace(c.Token) != ""
}

// IsOIDC reports whether the connection authenticates with OIDC + private_key_jwt.
func (c AIConnection) IsOIDC() bool {
	return c.Format == AIFormatLiteLLMOIDC || c.Provider == AIFormatLiteLLMOIDC
}

// IsLiteLLM reports whether the connection is a plain LiteLLM gateway (no OIDC).
func (c AIConnection) IsLiteLLM() bool {
	return c.Format == AIFormatLiteLLM || c.Provider == AIFormatLiteLLM
}

// LiteLLMStandard is the standard a litellm connection is asked in (openai by default).
func (c AIConnection) LiteLLMStandard() string {
	if c.LiteLLM != nil && c.LiteLLM.Standard == AIStandardAnthropic {
		return AIStandardAnthropic
	}
	return AIStandardOpenAI
}

// ClearSecrets drops every credential before a connection leaves the server.
func (c *AIConnection) ClearSecrets() {
	c.Token, c.Credentials, c.P12Password = "", "", ""
	if len(c.Headers) > 0 {
		headers := make([]AIHeader, len(c.Headers))
		for i, header := range c.Headers {
			headers[i] = AIHeader{Name: header.Name, HasValue: header.Value != ""}
		}
		c.Headers = headers
	}
}

// AIConnectionACL is one line of a connection's access list, as its owner reads it:
// who it is shared with, with what role, and since when.
type AIConnectionACL struct {
	UserID    string    `json:"userId"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Surname   string    `json:"surname"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
}

// AIMessage is one turn of a conversation as the chat endpoint takes it.
type AIMessage struct {
	Role    string `json:"role"`
	Message string `json:"message"`
}

// Chat roles.
const (
	AIChatRoleUser      = "user"
	AIChatRoleAssistant = "assistant"
	AIChatRoleSystem    = "system"
)

// AIConversation is a thread of questions and answers.
type AIConversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Count is how many exchanges it holds, for a list that shows the thread
	// without loading it.
	Count int `json:"count"`
	// Exchanges is the thread itself, oldest first; absent on the list.
	Exchanges []AIPrompt `json:"exchanges"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// AIPrompt is one stored exchange: a question and the answer it got, with the
// credit of what produced it.
type AIPrompt struct {
	ID         string         `json:"id"`
	Question   string         `json:"question"`
	Answer     string         `json:"answer"`
	Provider   string         `json:"provider"`
	Model      string         `json:"model"`
	Connection string         `json:"connection"`
	Usage      map[string]any `json:"usage"`
	CreatedAt  time.Time      `json:"createdAt"`
}

// AIConversationTitle is what a thread is called before anybody renames it: the
// first question, cut at a word boundary.
func AIConversationTitle(question string) string {
	const limit = 60
	title := strings.Join(strings.Fields(question), " ")
	if title == "" {
		return "New conversation"
	}
	if len(title) <= limit {
		return title
	}
	cut := strings.LastIndex(title[:limit], " ")
	if cut < 20 {
		cut = limit
	}
	return strings.TrimSpace(title[:cut]) + "..."
}
