package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwclock-api/internal/models"
)

// A plain litellm connection: the OpenAI standard at <base>/v1/chat/completions
// and the Anthropic one at <base>/v1/messages (with anthropic-version), the
// optional key as Bearer for both, no Authorization at all without a key, the
// extra headers sent as for every provider.
func TestAskLiteLLM(t *testing.T) {
	var seen []*http.Request
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r)
		if r.Header.Get("x-api-key") != "" || r.Header.Get("X-Tenant") != "acme" {
			t.Errorf("headers = %v", r.Header)
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			if r.Header.Get("anthropic-version") != "" {
				t.Errorf("openai with anthropic-version")
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"hello"}}],"model":"m"}`))
		case "/v1/messages":
			if r.Header.Get("anthropic-version") != "2023-06-01" {
				t.Errorf("anthropic-version = %q", r.Header.Get("anthropic-version"))
			}
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"hi"}],"model":"m"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer gateway.Close()

	client := New()
	request := Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}}
	for _, tc := range []struct {
		standard, base, key, answer, auth string
	}{
		{"", gateway.URL, "sk-litellm", "hello", "Bearer sk-litellm"},
		{models.AIStandardOpenAI, gateway.URL + "/v1/", "", "hello", ""},
		{models.AIStandardAnthropic, gateway.URL, "sk-litellm", "hi", "Bearer sk-litellm"},
		{models.AIStandardAnthropic, gateway.URL + "/v1", "", "hi", ""},
	} {
		seen = nil
		connection := models.AIConnection{
			Provider: models.AIFormatLiteLLM, Format: models.AIFormatLiteLLM, BaseURL: tc.base, Model: "m",
			Token: tc.key, Headers: []models.AIHeader{{Name: "X-Tenant", Value: "acme"}},
		}
		if tc.standard != "" {
			connection.LiteLLM = &models.AIConnectionLiteLLM{Standard: tc.standard}
		}
		resp, err := client.Ask(context.Background(), connection, request)
		if err != nil || resp.Message != tc.answer {
			t.Fatalf("%+v: %v %+v", tc, err, resp)
		}
		if len(seen) != 1 {
			t.Fatalf("%+v: %d calls", tc, len(seen))
		}
		if _, present := seen[0].Header["Authorization"]; present != (tc.auth != "") ||
			seen[0].Header.Get("Authorization") != tc.auth {
			t.Errorf("%+v: Authorization = %q", tc, seen[0].Header.Get("Authorization"))
		}
	}
}

// Base URL and model are required; the key is not.
func TestLiteLLMConfigured(t *testing.T) {
	c := models.AIConnection{Provider: models.AIFormatLiteLLM, Format: models.AIFormatLiteLLM, BaseURL: "https://gw", Model: "m"}
	if !c.Configured() {
		t.Error("a keyless litellm connection is not configured")
	}
	c.Model = ""
	if c.Configured() {
		t.Error("a litellm connection without model is configured")
	}
}

// The key never shows in a refusal nor in the test's reproduce console.
func TestLiteLLMKeyMasked(t *testing.T) {
	const key = "sk-litellm-secret"
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid key ` + key + `"}`))
	}))
	defer gateway.Close()
	connection := models.AIConnection{Provider: models.AIFormatLiteLLM, Format: models.AIFormatLiteLLM,
		BaseURL: gateway.URL, Model: "m", Token: key}

	_, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf("user", "x")}})
	var refused ErrRefused
	if !errors.As(err, &refused) || strings.Contains(err.Error(), key) {
		t.Fatalf("err = %v", err)
	}
	result := New().Probe(context.Background(), connection)
	if result.OK || result.Request == nil || result.Request.Headers["Authorization"] != "Bearer <API key>" ||
		!strings.HasSuffix(result.Request.URL, "/v1/chat/completions") {
		t.Fatalf("probe = %+v", result)
	}
	if strings.Contains(result.Body, key) {
		t.Errorf("key leaked: %s", result.Body)
	}
}
