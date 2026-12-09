package web_agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwclock/cmd/ai/agent"
)

type fakeProcessor struct{ err error }

func (f fakeProcessor) ProcessConversationWithUsage([]agent.AgentConversationMessage, agent.AgentSettings) (*agent.ConversationResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &agent.ConversationResult{Response: "hello", Usage: &agent.TokenUsage{Total: 3}}, nil
}

func post(t *testing.T, p conversationProcessor) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"message":"hi"}`))
	handleWebAgentRequest(rec, req, p)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return rec.Code, body
}

// A provider failure: 502 with status / message / usage plus upstream and the
// masked request (external adapter error shape, global/ai-instruct-6).
func TestWebAgentProviderError(t *testing.T) {
	failure := &agent.ProviderError{Message: "OpenAI API error: rate limited", HTTPCode: 429,
		Endpoint: "https://api.openai.com/v1/chat/completions", Step: agent.StepModel,
		Body: `{"error":{"message":"Rate limit reached"}}`,
		Request: &agent.ReproduceRequest{Method: "POST", URL: "https://api.openai.com/v1/chat/completions",
			Headers: map[string]string{"Authorization": "Bearer *******", "Content-Type": "application/json"},
			Body:    `{"model":"gpt-4o"}`}}
	code, body := post(t, fakeProcessor{err: fmt.Errorf("wrapped: %w", failure)})
	if code != http.StatusBadGateway || body["status"] != "ko" || body["message"] != "wrapped: OpenAI API error: rate limited" {
		t.Fatalf("%d %v", code, body)
	}
	if usage, ok := body["usage"].(map[string]any); !ok || len(usage) != 0 {
		t.Errorf("usage = %v", body["usage"])
	}
	upstream, _ := body["upstream"].(map[string]any)
	if upstream["http_code"] != float64(429) || upstream["endpoint"] != failure.Endpoint || upstream["step"] != "model" ||
		upstream["body"] != failure.Body {
		t.Errorf("upstream = %v", upstream)
	}
	request, _ := body["request"].(map[string]any)
	headers, _ := request["headers"].(map[string]any)
	if request["method"] != "POST" || request["url"] != failure.Request.URL || request["body"] != `{"model":"gpt-4o"}` ||
		headers["Authorization"] != "Bearer *******" {
		t.Errorf("request = %v", request)
	}
	if _, ok := body["token_request"]; ok {
		t.Error("token_request on a model failure")
	}
}

// The OIDC token call failed: token_request (with its form) replaces request;
// a network error has no http_code.
func TestWebAgentTokenError(t *testing.T) {
	failure := &agent.ProviderError{Message: "OIDC token request failed: dial tcp: refused",
		Endpoint: "https://idp.example.com/token", Step: agent.StepToken, Body: "dial tcp: refused",
		TokenRequest: &agent.ReproduceRequest{Method: "POST", URL: "https://idp.example.com/token",
			Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
			Body:    "client_assertion=*******&grant_type=client_credentials",
			Form:    map[string]string{"client_assertion": "*******", "grant_type": "client_credentials"}}}
	code, body := post(t, fakeProcessor{err: failure})
	if code != http.StatusBadGateway {
		t.Fatalf("%d %v", code, body)
	}
	upstream, _ := body["upstream"].(map[string]any)
	if _, ok := upstream["http_code"]; ok || upstream["step"] != "token" {
		t.Errorf("upstream = %v", upstream)
	}
	if _, ok := body["request"]; ok {
		t.Error("request on a token failure")
	}
	token, _ := body["token_request"].(map[string]any)
	form, _ := token["form"].(map[string]any)
	if token["url"] != "https://idp.example.com/token" || form["client_assertion"] != "*******" {
		t.Errorf("token_request = %v", token)
	}
}

// Any other failure is unchanged: 500, no details; a bad payload stays 400.
func TestWebAgentOtherFailures(t *testing.T) {
	code, body := post(t, fakeProcessor{err: errors.New("failed to list MCP tools: boom")})
	if code != http.StatusInternalServerError || body["status"] != "error" || body["message"] != "failed to list MCP tools: boom" {
		t.Errorf("%d %v", code, body)
	}
	for _, field := range []string{"upstream", "request", "token_request"} {
		if _, ok := body[field]; ok {
			t.Errorf("%s on a non-provider failure", field)
		}
	}

	rec := httptest.NewRecorder()
	handleWebAgentRequest(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{")), fakeProcessor{})
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "upstream") {
		t.Errorf("bad payload: %d %s", rec.Code, rec.Body.String())
	}

	code, body = post(t, fakeProcessor{})
	if code != http.StatusOK || body["status"] != "ok" {
		t.Errorf("ok: %d %v", code, body)
	}
}
