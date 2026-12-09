package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"cwclock-api/internal/models"
)

const (
	reproKey     = "sk-repro-secret-key"
	reproHeader  = "tenant-secret-value"
	reproToolKey = "ai-agent-q1w2e3"
)

// A failed traced prompt: the request to reproduce is the one sent, with the
// auth header, the extra header value, a query key, the secret-named JSON
// fields (also inside tool arguments and tool results, escaped) and the
// connection's secrets replaced by *******; the rest is as sent.
func TestTraceFailedMasksEverySecret(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer server.Close()
	connection := probeConn(server.URL)
	connection.Token = reproKey
	connection.Headers = []models.AIHeader{{Name: "X-Tenant", Value: reproHeader}}

	ctx, trace := WithTrace(context.Background())
	_, err := New().Ask(ctx, connection, Request{
		System: "skill",
		Messages: []Turn{
			TurnOf(models.AIChatRoleUser, "my key is "+reproKey),
			{Role: models.AIChatRoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Name: "cwclock_api",
				Args: []byte(`{"method":"POST","path":"/v1/x","body":{"api_key":"inline-arg-secret"}}`)}}},
			{Role: RoleTool, ToolCallID: "c1", ToolName: "cwclock_api",
				Text: `{"status":200,"body":"{\"token\":\"result-token-secret\",\"name\":\"` + reproToolKey + `\"}"}`},
		},
		Tools: []Tool{{Name: "cwclock_api", Description: "the API", Parameters: map[string]any{"type": "object"}}},
	})
	var refused ErrRefused
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v", err)
	}
	request, token := trace.Failed(connection, "tool-key-value-secret")
	if request == nil || token != nil {
		t.Fatalf("requests = %+v / %+v", request, token)
	}
	if request.Headers["Authorization"] != "Bearer "+MaskedSecret || request.Headers["X-Tenant"] != MaskedSecret ||
		request.Headers["Content-Type"] != "application/json" {
		t.Errorf("headers = %v", request.Headers)
	}
	if request.URL != server.URL+"/chat/completions" {
		t.Errorf("url = %q", request.URL)
	}
	all := request.URL + request.Body + strings.Join(mapValues(request.Headers), "\n")
	for _, secret := range []string{reproKey, reproHeader, reproToolKey, "inline-arg-secret", "result-token-secret"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q leaked: %s", secret, all)
		}
	}
	for _, kept := range []string{`"model":"gpt-x"`, `cwclock_api`, `"system"`, `my key is *******`, `api_key\":\"*******\"`} {
		if !strings.Contains(request.Body, kept) {
			t.Errorf("body lacks %q: %s", kept, request.Body)
		}
	}
}

// The OIDC token request failed: token_request with the assertion masked.
func TestTraceFailedTokenRequest(t *testing.T) {
	_, bundle := testP12(t, "secret")
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
	}))
	defer idp.Close()
	connection := models.AIConnection{
		Provider: models.AIFormatLiteLLMOIDC, Format: models.AIFormatLiteLLMOIDC, BaseURL: "https://llm.invalid", Model: "m",
		Credentials: credentialsJSON(t, bundle, nil), OIDC: &models.AIConnectionOIDC{TokenURL: idp.URL},
	}
	ctx, trace := WithTrace(context.Background())
	if _, err := New().Ask(ctx, connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}}); err == nil {
		t.Fatal("no error")
	}
	request, token := trace.Failed(connection)
	if request != nil || token == nil || token.URL != idp.URL {
		t.Fatalf("requests = %+v / %+v", request, token)
	}
	form, err := url.ParseQuery(token.Body)
	if err != nil || form.Get("client_assertion") != MaskedSecret || form.Get("grant_type") != "client_credentials" {
		t.Errorf("token request = %+v", token)
	}
}

// Nothing sent (not the provider's failure): no request.
func TestTraceFailedNothingSent(t *testing.T) {
	_, trace := WithTrace(context.Background())
	if request, token := trace.Failed(probeConn("https://x")); request != nil || token != nil {
		t.Fatalf("requests = %+v / %+v", request, token)
	}
	var none *Trace
	if request, token := none.Failed(probeConn("https://x")); request != nil || token != nil {
		t.Fatal("a nil trace has requests")
	}
}

// A key in the query string (Gemini's ?key=) is masked, the rest kept.
func TestMaskURL(t *testing.T) {
	got := maskURL("https://g.example/v1beta/models/m:generateContent?key=abc123&alt=sse#f")
	if got != "https://g.example/v1beta/models/m:generateContent?key=*******&alt=sse#f" {
		t.Errorf("masked url = %q", got)
	}
	if got := maskURL("https://g.example/v1"); got != "https://g.example/v1" {
		t.Errorf("url = %q", got)
	}
}

func TestSecretName(t *testing.T) {
	for _, name := range []string{"api_key", "apiKey", "APIKEY", "token", "access_token", "x-auth-token", "secret",
		"client_secret", "password", "authorization", "key", "client_assertion", "x-litellm-api-key"} {
		if !SecretName(name) {
			t.Errorf("%q is not a secret's name", name)
		}
	}
	for _, name := range []string{"max_tokens", "model", "name", "client_assertion_type", "grant_type", "keys", "path"} {
		if SecretName(name) {
			t.Errorf("%q is a secret's name", name)
		}
	}
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
