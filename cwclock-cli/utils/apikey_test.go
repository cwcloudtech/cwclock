package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIKeyMiddleware(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, c := range []struct {
		key, path, header, value string
		want                     int
	}{
		{"", "/", "", "", 200},
		{"s3cret", "/", "", "", 401},
		{"s3cret", "/", APIKeyHeader, "wrong", 401},
		{"s3cret", "/", APIKeyHeader, "s3cret", 200},
		{"s3cret", "/", "Authorization", "Bearer s3cret", 200},
		{"s3cret", "/", "Authorization", "Basic s3cret", 401},
		{"s3cret", "/health", "", "", 200},
		{"s3cret", "/gitlab", "", "", 401},
		{"s3cret", "/health/x", "", "", 401},
	} {
		req := httptest.NewRequest(http.MethodPost, c.path, nil)
		if c.header != "" {
			req.Header.Set(c.header, c.value)
		}
		rec := httptest.NewRecorder()
		APIKeyMiddleware(ok, c.key, "/health").ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%+v: got %d", c, rec.Code)
		}
	}
}

// A browser (aristochat) sends its preflight without the key, and must be able to read the 401.
func TestAPIKeyBehindCors(t *testing.T) {
	h := CorsMiddleware(APIKeyMiddleware(http.NotFoundHandler(), "s3cret"), []string{"*"})
	req := httptest.NewRequest(http.MethodOptions, "/", nil)
	req.Header.Set("Origin", "https://chat.example.com")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Headers") != "Authorization, Content-Type, X-Api-Key" {
		t.Errorf("preflight: %d %v", rec.Code, rec.Header())
	}
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Origin", "https://chat.example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("post: %d %v", rec.Code, rec.Header())
	}
}
