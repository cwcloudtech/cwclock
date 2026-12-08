package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// litellm: CWCLOCK_LITELLM_* configure it; OpenAI at <base>/v1/chat/completions,
// Anthropic at <base>/v1/messages (anthropic-version), the optional key as
// Bearer for both, no Authorization without a key, the extra headers sent.
func TestLiteLLMProvider(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no ~/.cwclock/config
	t.Setenv(additionalHeadersEnv, `{"X-Tenant":"comwork"}`)
	var auth []string
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_, hasAuth := r.Header["Authorization"]
		if hasAuth {
			auth = append(auth, r.Header.Get("Authorization"))
		} else {
			auth = append(auth, "<none>")
		}
		if r.Header.Get("X-Tenant") != "comwork" || r.Header.Get("x-api-key") != "" {
			t.Errorf("headers = %v", r.Header)
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
		case "/v1/messages":
			if r.Header.Get("anthropic-version") != "2023-06-01" {
				t.Errorf("anthropic-version = %q", r.Header.Get("anthropic-version"))
			}
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	t.Setenv("CWCLOCK_LITELLM_BASE_URL", srv.URL)
	t.Setenv("CWCLOCK_LITELLM_MODEL", "gw-model")
	t.Setenv("CWCLOCK_LITELLM_API_KEY", "sk-litellm")
	agent := NewLLMAgent("", "", "litellm")
	if agent.provider != providerLiteLLM || agent.standard != oidcStandardOpenAI || agent.modelName != "gw-model" ||
		agent.liteLLMErr != nil || agent.providerBaseUrl != srv.URL+"/v1" {
		t.Fatalf("agent = %+v", agent)
	}
	if _, err := agent.callOpenAI(ctx, OpenAIChatCompletionRequest{Model: "m"}); err != nil {
		t.Errorf("openai: %v", err)
	}

	t.Setenv("CWCLOCK_LITELLM_STANDARD", "Anthropic")
	t.Setenv("CWCLOCK_LITELLM_BASE_URL", srv.URL+"/v1/")
	agent = NewLLMAgent("", "", "litellm")
	if agent.standard != oidcStandardAnthropic || agent.providerBaseUrl != srv.URL+"/v1" {
		t.Fatalf("agent = %+v", agent)
	}
	if _, err := agent.callClaude(ctx, ClaudeRequest{Model: "m"}); err != nil {
		t.Errorf("anthropic: %v", err)
	}

	t.Setenv("CWCLOCK_LITELLM_API_KEY", "")
	agent = NewLLMAgent("", "", "litellm")
	if _, err := agent.callClaude(ctx, ClaudeRequest{Model: "m"}); err != nil {
		t.Errorf("anthropic without key: %v", err)
	}
	t.Setenv("CWCLOCK_LITELLM_STANDARD", "")
	agent = NewLLMAgent("", "", "litellm")
	if _, err := agent.callOpenAI(ctx, OpenAIChatCompletionRequest{Model: "m"}); err != nil {
		t.Errorf("openai without key: %v", err)
	}

	want := []string{"Bearer sk-litellm", "Bearer sk-litellm", "<none>", "<none>"}
	wantPaths := []string{"/v1/chat/completions", "/v1/messages", "/v1/messages", "/v1/chat/completions"}
	if strings.Join(auth, "|") != strings.Join(want, "|") || strings.Join(paths, "|") != strings.Join(wantPaths, "|") {
		t.Errorf("auth = %v, paths = %v", auth, paths)
	}
}

// An invalid standard, a missing base URL or model are refused on the first
// prompt; the key never shows in an upstream error.
func TestLiteLLMValidationAndMasking(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CWCLOCK_LITELLM_BASE_URL", "https://gw.example.com")
	t.Setenv("CWCLOCK_LITELLM_STANDARD", "gemini")
	t.Setenv("CWCLOCK_LITELLM_MODEL", "m")
	msgs := []AgentConversationMessage{{Role: "user", Message: "hi"}}
	if _, err := NewLLMAgent("", "", "litellm").ProcessConversation(msgs, AgentSettings{}); err == nil ||
		!strings.Contains(err.Error(), "litellm_standard") {
		t.Errorf("invalid standard: %v", err)
	}
	t.Setenv("CWCLOCK_LITELLM_STANDARD", "openai")
	t.Setenv("CWCLOCK_LITELLM_MODEL", "")
	if _, err := NewLLMAgent("", "", "litellm").ProcessConversation(msgs, AgentSettings{}); err == nil ||
		!strings.Contains(err.Error(), "litellm_model") {
		t.Errorf("no model: %v", err)
	}
	t.Setenv("CWCLOCK_LITELLM_BASE_URL", "")
	if _, err := NewLLMAgent("", "m", "litellm").ProcessConversation(msgs, AgentSettings{}); err == nil ||
		!strings.Contains(err.Error(), "litellm_base_url") {
		t.Errorf("no base URL: %v", err)
	}

	const key = "sk-litellm-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad key ` + key + `"}`))
	}))
	defer srv.Close()
	t.Setenv("CWCLOCK_LITELLM_BASE_URL", srv.URL)
	t.Setenv("CWCLOCK_LITELLM_API_KEY", key)
	agent := NewLLMAgent("", "m", "litellm")
	if _, err := agent.callOpenAI(context.Background(), OpenAIChatCompletionRequest{Model: "m"}); err == nil ||
		strings.Contains(err.Error(), key) {
		t.Errorf("key leaked: %v", err)
	}
}
