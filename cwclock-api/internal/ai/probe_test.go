package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"cwclock-api/internal/models"
)

const probeKey = "sk-probe-secret-key"

func probeConn(base string) models.AIConnection {
	return models.AIConnection{
		Provider: "openai", Format: models.AIFormatOpenAI, BaseURL: base, Model: "gpt-x", Token: probeKey,
		Headers: []models.AIHeader{{Name: "X-Tenant", Value: "tenant-secret-value"}},
	}
}

// A success: 200, the duration, the endpoint, and the request to reproduce
// with the static secrets as placeholders.
func TestProbeSuccessAndRequestObject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+probeKey || r.Header.Get("X-Tenant") != "tenant-secret-value" {
			t.Errorf("headers sent = %v", r.Header)
		}
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.MaxTokens != probeMaxTokens {
			t.Errorf("max_tokens = %d", body.MaxTokens)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}],"model":"gpt-x-2025"}`))
	}))
	defer server.Close()

	result := New().Probe(context.Background(), probeConn(server.URL))
	if !result.OK || result.HTTPCode == nil || *result.HTTPCode != 200 || result.Step != "" ||
		result.Model != "gpt-x-2025" || result.Answer != "OK" {
		t.Fatalf("result = %+v", result)
	}
	if result.Endpoint != server.URL+"/chat/completions" {
		t.Errorf("endpoint = %q", result.Endpoint)
	}
	req := result.Request
	if req == nil || req.Method != http.MethodPost || req.URL != result.Endpoint {
		t.Fatalf("request = %+v", req)
	}
	if req.Headers["Authorization"] != "Bearer <API key>" || req.Headers["X-Tenant"] != "<value of X-Tenant>" ||
		req.Headers["Content-Type"] != "application/json" {
		t.Errorf("request headers = %v", req.Headers)
	}
	if !strings.Contains(req.Body, `"model":"gpt-x"`) || req.BearerExpiresAt != "" || result.TokenRequest != nil {
		t.Errorf("request = %+v", req)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), probeKey) || strings.Contains(string(encoded), "tenant-secret-value") {
		t.Errorf("a static secret leaked: %s", encoded)
	}
}

// The other formats' key headers are placeholders too.
func TestProbeKeyHeadersArePlaceholders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"OK"}]}`))
	}))
	defer server.Close()
	connection := probeConn(server.URL)
	connection.Format = models.AIFormatAnthropic
	result := New().Probe(context.Background(), connection)
	if !result.OK || result.Request.Headers["X-Api-Key"] != "<API key>" {
		t.Errorf("anthropic = %+v %v", result, result.Request)
	}
}

// A provider refusal: ok=false, step model, its code and its body, the
// secrets the provider echoes masked.
func TestProbeProviderError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided: ` + probeKey + ` (tenant tenant-secret-value)"}}`))
	}))
	defer server.Close()

	result := New().Probe(context.Background(), probeConn(server.URL))
	if result.OK || result.Step != ProbeStepModel || result.HTTPCode == nil || *result.HTTPCode != 401 {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Body, "Incorrect API key provided: ***") ||
		strings.Contains(result.Body, probeKey) || strings.Contains(result.Body, "tenant-secret-value") {
		t.Errorf("body = %q", result.Body)
	}
	if result.Request == nil || result.Request.Headers["Authorization"] != "Bearer <API key>" {
		t.Errorf("request = %+v", result.Request)
	}
}

// A network error: no HTTP code, the error as the body.
func TestProbeNetworkError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	base := server.URL
	server.Close()
	result := New().Probe(context.Background(), probeConn(base))
	if result.OK || result.HTTPCode != nil || result.Step != ProbeStepModel || result.Body == "" ||
		result.Endpoint != base+"/chat/completions" {
		t.Errorf("result = %+v", result)
	}
}

// The OIDC token endpoint refusing: step token, its code and body, and the
// token request with the signed assertion in clear.
func TestProbeOIDCTokenError(t *testing.T) {
	_, bundle := testP12(t, "secret")
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"bad assertion"}`))
	}))
	defer idp.Close()
	connection := models.AIConnection{
		Provider: models.AIFormatLiteLLMOIDC, Format: models.AIFormatLiteLLMOIDC, BaseURL: "https://llm.invalid", Model: "m",
		Credentials: credentialsJSON(t, bundle, nil), OIDC: &models.AIConnectionOIDC{TokenURL: idp.URL},
	}
	result := New().Probe(context.Background(), connection)
	if result.OK || result.Step != ProbeStepToken || result.HTTPCode == nil || *result.HTTPCode != 400 ||
		result.Endpoint != idp.URL || !strings.Contains(result.Body, "invalid_client") {
		t.Fatalf("result = %+v", result)
	}
	if result.Request != nil || result.TokenRequest == nil {
		t.Fatalf("requests = %+v / %+v", result.Request, result.TokenRequest)
	}
	form, err := url.ParseQuery(result.TokenRequest.Body)
	if err != nil || form.Get("grant_type") != "client_credentials" || strings.Count(form.Get("client_assertion"), ".") != 2 {
		t.Errorf("token request = %+v", result.TokenRequest)
	}
}

// An OIDC success: the access token is the Bearer in clear, with its expiry;
// the body and the answer never carry it.
func TestProbeOIDCBearerInClear(t *testing.T) {
	_, bundle := testP12(t, "secret")
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"access-token-123","expires_in":600}`))
	}))
	defer idp.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer gateway.Close()
	connection := models.AIConnection{
		Provider: models.AIFormatLiteLLMOIDC, Format: models.AIFormatLiteLLMOIDC, BaseURL: gateway.URL, Model: "m",
		Credentials: credentialsJSON(t, bundle, nil), OIDC: &models.AIConnectionOIDC{TokenURL: idp.URL},
		Headers: []models.AIHeader{{Name: "APIKEY", Value: "gateway-key-secret"}},
	}
	result := New().Probe(context.Background(), connection)
	if !result.OK || result.Request == nil || result.TokenRequest == nil {
		t.Fatalf("result = %+v", result)
	}
	if result.Request.Headers["Authorization"] != "Bearer access-token-123" || result.Request.Headers["Apikey"] != "<value of APIKEY>" {
		t.Errorf("headers = %v", result.Request.Headers)
	}
	expiry, err := time.Parse(time.RFC3339, result.Request.BearerExpiresAt)
	if err != nil || time.Until(expiry) < 5*time.Minute || time.Until(expiry) > 11*time.Minute {
		t.Errorf("bearer_expires_at = %q", result.Request.BearerExpiresAt)
	}
	if result.Request.URL != gateway.URL+"/v1/chat/completions" {
		t.Errorf("url = %q", result.Request.URL)
	}
}
