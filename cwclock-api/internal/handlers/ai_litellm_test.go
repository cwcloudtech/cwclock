package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwclock-api/internal/ai"
	"cwclock-api/internal/models"
)

var liteLLMProvider = models.AIProvider{Name: models.AIFormatLiteLLM, Format: models.AIFormatLiteLLM}

// litellm (global/ai-instruct-4): base URL and model required, standard openai
// by default (absent on update keeps the stored one), anything else refused,
// the API key optional.
func TestNormalizeLiteLLM(t *testing.T) {
	h := &AIHandler{}
	ok := func(p aiConnectionPayload, stored *models.AIConnection) models.AIConnection {
		t.Helper()
		rec := httptest.NewRecorder()
		got, valid := h.normalizeWith(rec, liteLLMProvider, p, stored)
		if !valid {
			t.Fatalf("%+v refused: %s", p, rec.Body.String())
		}
		return got
	}
	refused := func(p aiConnectionPayload, code string) {
		t.Helper()
		rec := httptest.NewRecorder()
		if _, valid := h.normalizeWith(rec, liteLLMProvider, p, nil); valid || rec.Code != http.StatusBadRequest ||
			!strings.Contains(rec.Body.String(), code) {
			t.Fatalf("%+v: %d %s", p, rec.Code, rec.Body.String())
		}
	}

	got := ok(aiConnectionPayload{Provider: "litellm", BaseURL: "https://gw.example.com", Model: "m"}, nil)
	if got.LiteLLM == nil || got.LiteLLM.Standard != models.AIStandardOpenAI || got.Token != "" {
		t.Errorf("default standard: %+v", got)
	}
	got = ok(aiConnectionPayload{Provider: "litellm", BaseURL: "https://gw.example.com", Model: "m",
		Standard: " Anthropic ", Token: "sk-1"}, nil)
	if got.LiteLLM.Standard != models.AIStandardAnthropic || got.Token != "sk-1" {
		t.Errorf("anthropic: %+v", got)
	}
	stored := got
	if got = ok(aiConnectionPayload{Provider: "litellm", BaseURL: "https://gw.example.com", Model: "m"}, &stored); got.LiteLLM.Standard != models.AIStandardAnthropic {
		t.Errorf("absent standard must keep the stored one: %+v", got.LiteLLM)
	}

	refused(aiConnectionPayload{Provider: "litellm", BaseURL: "https://gw.example.com", Model: "m", Standard: "gemini"}, codeAIStandard)
	refused(aiConnectionPayload{Provider: "litellm", BaseURL: "https://gw.example.com"}, codeAIModelRequired)
	refused(aiConnectionPayload{Provider: "litellm", Model: "m"}, codeAIBaseURL)
}

// A test without a key sends no Authorization; a blank key on an edited
// subscription is the stored one (sent as Bearer, shown as a placeholder).
func TestProbeLiteLLMKey(t *testing.T) {
	var auth []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		auth = append(auth, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer server.Close()

	var notices []string
	h := probeHandler(&notices)
	payload := aiConnectionPayload{Provider: "litellm", BaseURL: server.URL, Model: "m"}
	rec := httptest.NewRecorder()
	h.probe(rec, httptest.NewRequest(http.MethodPost, "/v1/ai/connections/test", nil), liteLLMProvider, payload, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("keyless: %d %s", rec.Code, rec.Body.String())
	}

	stored := &models.AIConnection{ID: "c1", Provider: "litellm", BaseURL: server.URL, Model: "m", Token: storedKey,
		LiteLLM: &models.AIConnectionLiteLLM{Standard: models.AIStandardOpenAI}}
	rec = httptest.NewRecorder()
	h.probe(rec, httptest.NewRequest(http.MethodPost, "/v1/ai/connections/test", nil), liteLLMProvider, payload, stored)
	var result ai.ProbeResult
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), storedKey) ||
		json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Request == nil ||
		result.Request.Headers["Authorization"] != "Bearer <API key>" {
		t.Fatalf("stored key: %d %s", rec.Code, rec.Body.String())
	}
	if len(auth) != 2 || auth[0] != "" || auth[1] != "Bearer "+storedKey {
		t.Errorf("Authorization sent = %q", auth)
	}
}
