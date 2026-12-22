package utils

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// APIKeyHeader carries the API key of the web agent and of the MCP server.
const APIKeyHeader = "X-Api-Key"

// APIKeyMiddleware requires apiKey in the X-Api-Key header, or as "Authorization: Bearer", on every path but
// openPaths. A blank apiKey means no authentication.
func APIKeyMiddleware(next http.Handler, apiKey string, openPaths ...string) http.Handler {
	apiKey = strings.TrimSpace(apiKey)
	if IsBlank(apiKey) {
		return next
	}

	want := sha256.Sum256([]byte(apiKey)) // hashed: constant length
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slices.Contains(openPaths, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		key := r.Header.Get(APIKeyHeader)
		if scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " "); IsBlank(key) && ok && strings.EqualFold(scheme, "Bearer") {
			key = token
		}

		got := sha256.Sum256([]byte(strings.TrimSpace(key)))
		if subtle.ConstantTimeCompare(got[:], want[:]) == 1 {
			next.ServeHTTP(w, r)
			return
		}

		reason := If(IsBlank(key), "missing", "invalid") + " " + APIKeyHeader + " header"
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "message": reason, "usage": map[string]any{}})
	})
}
