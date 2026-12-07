package ai

import (
	"net/http"
	"strings"

	"cwclock-api/internal/models"
)

// Optional extra headers on a connection (global/ai-instruct-2): a gateway or a
// proxy in front of the model may want its own header (X-Api-Key, a tenant or
// routing header, a tracing header...). They go with every request to the model
// API, never with the OIDC token request, and never override the headers the
// client sets itself.

// MaxExtraHeaders is how many extra headers a connection may carry.
const MaxExtraHeaders = 20

// reservedHeaders are set by the client itself and can't be overridden
// (compared case-insensitively).
var reservedHeaders = map[string]bool{
	"authorization":     true,
	"x-api-key":         true,
	"x-goog-api-key":    true,
	"anthropic-version": true,
	"content-type":      true,
	"accept":            true,
	"x-auth-token":      true,
}

// IsReservedHeader reports whether name is one of the headers the client sets itself.
func IsReservedHeader(name string) bool {
	return reservedHeaders[strings.ToLower(strings.TrimSpace(name))]
}

// The reasons ValidateHeaders refuses a list, one i18n code each.
const (
	HeaderErrTooMany   = "tooMany"
	HeaderErrName      = "name"
	HeaderErrReserved  = "reserved"
	HeaderErrDuplicate = "duplicate"
	HeaderErrValue     = "value"
)

const headerErrMessageBase = "invalid extra header"

// ErrHeader is a refused extra header list: Reason is one of the HeaderErr*
// constants, Name the offending header (never its value).
type ErrHeader struct {
	Reason string
	Name   string
}

func (e ErrHeader) Error() string {
	switch e.Reason {
	case HeaderErrTooMany:
		return "too many extra headers (at most 20)"
	case HeaderErrName:
		return headerErrMessageBase + " name: " + strings.TrimSpace(e.Name)
	case HeaderErrReserved:
		return "the header " + e.Name + " is set by the application and can't be overridden"
	case HeaderErrDuplicate:
		return "duplicate extra header: " + e.Name
	case HeaderErrValue:
		return "the value of the header " + e.Name + " can't contain a line break"
	}
	return headerErrMessageBase
}

// isTokenChar is an RFC 7230 tchar.
func isTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}

// ValidHeaderName reports whether name is a non-empty RFC 7230 token.
func ValidHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !isTokenChar(name[i]) {
			return false
		}
	}
	return true
}

// ValidateHeaders refuses more than MaxExtraHeaders headers, an empty or invalid
// name, a reserved name, a duplicate (case-insensitive) or a value with a CR/LF.
// Names are expected trimmed.
func ValidateHeaders(headers []models.AIHeader) error {
	if len(headers) > MaxExtraHeaders {
		return ErrHeader{Reason: HeaderErrTooMany}
	}
	seen := make(map[string]bool, len(headers))
	for _, header := range headers {
		if !ValidHeaderName(header.Name) {
			return ErrHeader{Reason: HeaderErrName, Name: header.Name}
		}
		key := strings.ToLower(header.Name)
		if reservedHeaders[key] {
			return ErrHeader{Reason: HeaderErrReserved, Name: header.Name}
		}
		if seen[key] {
			return ErrHeader{Reason: HeaderErrDuplicate, Name: header.Name}
		}
		seen[key] = true
		if strings.ContainsAny(header.Value, "\r\n") {
			return ErrHeader{Reason: HeaderErrValue, Name: header.Name}
		}
	}
	return nil
}

// setExtraHeaders adds the connection's extra headers to req. Called before the
// client sets its own, which therefore win; reserved and malformed ones are
// skipped as a second line of defence behind ValidateHeaders.
func setExtraHeaders(req *http.Request, connection models.AIConnection) {
	for _, header := range connection.Headers {
		name := strings.TrimSpace(header.Name)
		if !ValidHeaderName(name) || IsReservedHeader(name) || strings.ContainsAny(header.Value, "\r\n") {
			continue
		}
		req.Header.Set(name, header.Value)
	}
}

// maskSecrets hides the connection's secrets (key, extra header values) in a
// provider's answer before it travels into an error, a log line or a screen.
func maskSecrets(text string, connection models.AIConnection) string {
	secrets := []string{connection.Token}
	for _, header := range connection.Headers {
		secrets = append(secrets, header.Value)
	}
	for _, secret := range secrets {
		if len(strings.TrimSpace(secret)) < 4 {
			continue // too short to mask without mangling the message
		}
		text = strings.ReplaceAll(text, secret, "***")
	}
	return text
}
