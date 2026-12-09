package handlers

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"cwclock-api/internal/ai"
	"cwclock-api/internal/models"
)

// alertRecorder is a response recorder that, like the tracing middleware's,
// receives the undisclosed detail of a 5xx (what the [ERROR] Discord alert
// carries).
type alertRecorder struct {
	*httptest.ResponseRecorder
	detail string
}

func (a *alertRecorder) ReportServerError(detail string) { a.detail = detail }

const (
	chatKey       = "sk-chat-secret-key"
	chatHeader    = "chat-header-secret"
	chatToolKey   = "cwk-tool-key-secret-value"
	chatToolName  = "ai-agent-a1b2c3"
	chatResultTok = "tool-result-token-secret"
)

// A chat prompt the provider fails after a tool round: the 502 keeps the
// generic message and its i18n code, and carries the request to reproduce with
// every secret masked (auth header, extra header value, the ai-agent tool key,
// secret fields of the tools payload); the log and the alert don't carry it
// (global/ai-instruct-5).
func TestChatFailureReturnsMaskedRequest(t *testing.T) {
	// The cwclock API the tool calls: echoes the tool key, like a list of API keys.
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != chatToolKey {
			t.Errorf("tool key sent = %q", r.Header.Get("X-Api-Key"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"` + chatToolName + `","token":"` + chatResultTok + `","key":"` + chatToolKey + `"}]`))
	}))
	defer api.Close()

	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"id":"c1","type":"function","function":` +
				`{"name":"cwclock_api","arguments":"{\"method\":\"GET\",\"path\":\"/v1/apikeys\",\"api_key\":\"inline-arg-secret\"}"}}]}}]}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"quota exceeded","access_token":"echoed-upstream-token"}`))
	}))
	defer provider.Close()

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	h := &AIHandler{client: ai.New(), apiBaseURL: api.URL}
	connection := models.AIConnection{Provider: "openai", Format: models.AIFormatOpenAI, BaseURL: provider.URL,
		Model: "gpt-x", Token: chatKey, Headers: []models.AIHeader{{Name: "X-Tenant", Value: chatHeader}}}
	rec := &alertRecorder{ResponseRecorder: httptest.NewRecorder()}
	_, ok := h.agentLoop(rec, httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil), connection,
		ai.Request{System: "skill", Messages: []ai.Turn{ai.TurnOf(models.AIChatRoleUser, "list my keys")}}, chatToolKey)
	if ok || rec.Code != http.StatusBadGateway {
		t.Fatalf("%v %d %s", ok, rec.Code, rec.Body.String())
	}

	var body upstreamErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.I18nCode != codeAIRefused || body.Message != genericServerMessage || body.Request == nil || body.TokenRequest != nil {
		t.Fatalf("body = %s", rec.Body.String())
	}
	// The provider's answer too, for the troubleshooting console, masked the same way.
	if body.Upstream == nil || body.Upstream.HTTPCode == nil || *body.Upstream.HTTPCode != http.StatusTooManyRequests ||
		!strings.Contains(body.Upstream.Body, "quota exceeded") || !strings.Contains(body.Upstream.Body, `"access_token":"*******"`) {
		t.Errorf("upstream = %+v", body.Upstream)
	}
	request := body.Request
	if request.Method != http.MethodPost || request.URL != provider.URL+"/chat/completions" ||
		request.Headers["Authorization"] != "Bearer *******" || request.Headers["X-Tenant"] != "*******" {
		t.Errorf("request = %+v", request)
	}
	for _, kept := range []string{"cwclock_api", `"model":"gpt-x"`, "list my keys", "/v1/apikeys", "*******"} {
		if !strings.Contains(request.Body, kept) {
			t.Errorf("body lacks %q: %s", kept, request.Body)
		}
	}
	for _, secret := range []string{chatKey, chatHeader, chatToolKey, chatToolName, chatResultTok, "inline-arg-secret"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("%q leaked in the response: %s", secret, rec.Body.String())
		}
	}

	// Neither the log nor the alert carry the request (nor a secret).
	for name, text := range map[string]string{"log": logs.String(), "alert": rec.detail} {
		for _, leak := range []string{"list my keys", "/v1/apikeys", "*******", chatKey, chatHeader, chatToolKey, chatToolName} {
			if strings.Contains(text, leak) {
				t.Errorf("the %s carries %q: %s", name, leak, text)
			}
		}
	}
	if !strings.Contains(rec.detail, "quota exceeded") {
		t.Errorf("alert detail = %q", rec.detail)
	}
}

// A provider that can't be reached: the upstream code, still with the request.
func TestChatNetworkErrorReturnsRequest(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	provider.Close()
	h := &AIHandler{client: ai.New()}
	connection := models.AIConnection{Provider: "openai", Format: models.AIFormatOpenAI, BaseURL: provider.URL,
		Model: "gpt-x", Token: chatKey}
	rec := httptest.NewRecorder()
	h.agentLoop(rec, httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil), connection,
		ai.Request{Messages: []ai.Turn{ai.TurnOf(models.AIChatRoleUser, "hi")}}, "")
	var body upstreamErrorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusBadGateway || body.I18nCode != codeAIUpstream || body.Request == nil ||
		body.Upstream == nil || body.Upstream.HTTPCode != nil || body.Upstream.Body == "" ||
		strings.Contains(rec.Body.String(), chatKey) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// Not the provider's failure (no subscription): no request.
func TestChatNotConfiguredHasNoRequest(t *testing.T) {
	h := &AIHandler{client: ai.New()}
	rec := httptest.NewRecorder()
	h.agentLoop(rec, httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil), models.AIConnection{},
		ai.Request{Messages: []ai.Turn{ai.TurnOf(models.AIChatRoleUser, "hi")}}, "")
	if rec.Code != http.StatusPreconditionRequired || strings.Contains(rec.Body.String(), `"request"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}
