package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
)

// AI_PROVIDER_ADDITIONAL_HEADERS (global/ai-instruct-2): an optional JSON object
// of extra HTTP headers, e.g. {"X-Gateway-Key":"abc","X-Tenant":"comwork"},
// added to every request to the AI provider (never to the OIDC token request).
// The CLI's own headers win and can't be overridden. The values may be secrets:
// they are never printed, and errors name the variable, never a value.

const (
	additionalHeadersEnv = "AI_PROVIDER_ADDITIONAL_HEADERS"
	maxAdditionalHeaders = 20
)

// protectedHeaders are set by the CLI itself (compared case-insensitively).
var protectedHeaders = map[string]bool{
	"authorization":     true,
	"x-api-key":         true,
	"x-goog-api-key":    true,
	"anthropic-version": true,
	"content-type":      true,
	"accept":            true,
	"x-auth-token":      true,
}

type extraHeader struct {
	name  string
	value string
}

func isHeaderTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}

// validHeaderName reports whether name is a non-empty RFC 7230 token.
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !isHeaderTokenChar(name[i]) {
			return false
		}
	}
	return true
}

func additionalHeadersError(reason string) error {
	return fmt.Errorf("%s: %s", additionalHeadersEnv, reason)
}

// parseAdditionalHeaders validates the variable's value: a JSON object of
// string values, at most 20 headers, RFC 7230 names, no protected or
// duplicate (case-insensitive) name, no CR/LF in a value. Blank = none.
func parseAdditionalHeaders(raw string) ([]extraHeader, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || doc == nil {
		// the decoder's message may quote the input: never relay it
		return nil, additionalHeadersError(`invalid JSON, expected an object like {"X-Tenant":"value"}`)
	}
	if len(doc) > maxAdditionalHeaders {
		return nil, additionalHeadersError(fmt.Sprintf("too many headers (at most %d)", maxAdditionalHeaders))
	}
	names := make([]string, 0, len(doc))
	for name := range doc {
		names = append(names, name)
	}
	sort.Strings(names)
	seen := map[string]bool{}
	headers := make([]extraHeader, 0, len(doc))
	for _, name := range names {
		if !validHeaderName(name) {
			return nil, additionalHeadersError(fmt.Sprintf("invalid header name %q", name))
		}
		key := strings.ToLower(name)
		if protectedHeaders[key] {
			return nil, additionalHeadersError(fmt.Sprintf("the header %s is set by cwclock and can't be overridden", name))
		}
		if seen[key] {
			return nil, additionalHeadersError(fmt.Sprintf("duplicate header %s", name))
		}
		seen[key] = true
		var value string
		if err := json.Unmarshal(doc[name], &value); err != nil {
			return nil, additionalHeadersError(fmt.Sprintf("the value of the header %s must be a string", name))
		}
		if strings.ContainsAny(value, "\r\n") {
			return nil, additionalHeadersError(fmt.Sprintf("the value of the header %s can't contain a line break", name))
		}
		headers = append(headers, extraHeader{name: name, value: value})
	}
	return headers, nil
}

// loadAdditionalHeaders reads the variable from the environment.
func loadAdditionalHeaders() ([]extraHeader, error) {
	return parseAdditionalHeaders(os.Getenv(additionalHeadersEnv))
}

// setAdditionalHeaders adds the extra headers to req. Called before the CLI
// sets its own headers, which therefore win.
func setAdditionalHeaders(req *http.Request, headers []extraHeader) {
	for _, header := range headers {
		if protectedHeaders[strings.ToLower(header.name)] {
			continue
		}
		req.Header.Set(header.name, header.value)
	}
}
