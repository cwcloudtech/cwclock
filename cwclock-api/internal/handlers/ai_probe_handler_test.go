package handlers

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwclock-api/internal/ai"
	"cwclock-api/internal/models"
)

const (
	storedKey    = "sk-stored-secret-key"
	storedHeader = "stored-header-secret"
)

var openAIProvider = models.AIProvider{Name: "openai", Format: models.AIFormatOpenAI, DefaultModel: "gpt-x"}

func probeHandler(notices *[]string) *AIHandler {
	return &AIHandler{client: ai.New(), notice: func(text string) { *notices = append(*notices, text) }}
}

func runProbe(t *testing.T, h *AIHandler, p aiConnectionPayload, stored *models.AIConnection) (*httptest.ResponseRecorder, ai.ProbeResult) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.probe(rec, httptest.NewRequest(http.MethodPost, "/v1/ai/connections/test", nil), openAIProvider, p, stored)
	var result ai.ProbeResult
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return rec, result
}

// The blank secrets of an edited subscription (key, header values) are taken
// from the stored one; nothing is notified on a success.
func TestProbeBlankSecretsFromStored(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+storedKey || r.Header.Get("X-Tenant") != storedHeader ||
			r.Header.Get("X-New") != "fresh" {
			t.Errorf("headers sent = %v", r.Header)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer server.Close()

	var notices []string
	stored := &models.AIConnection{ID: "c1", Provider: "openai", BaseURL: server.URL, Token: storedKey,
		Headers: []models.AIHeader{{Name: "X-Tenant", Value: storedHeader, HasValue: true}}}
	headers := []aiHeaderPayload{{Name: "X-Tenant"}, {Name: "X-New", Value: "fresh"}}
	rec, result := runProbe(t, probeHandler(&notices), aiConnectionPayload{Provider: "openai", BaseURL: server.URL,
		Headers: &headers}, stored)
	if rec.Code != http.StatusOK || !result.OK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if result.Request.Headers["Authorization"] != "Bearer <API key>" || result.Request.Headers["X-Tenant"] != "<value of X-Tenant>" {
		t.Errorf("request headers = %v", result.Request.Headers)
	}
	if strings.Contains(rec.Body.String(), storedKey) || strings.Contains(rec.Body.String(), storedHeader) {
		t.Errorf("a secret leaked: %s", rec.Body.String())
	}
	if len(notices) != 0 {
		t.Errorf("a success was notified: %v", notices)
	}
}

// Validated like a save: a new subscription needs a key, a reserved header is
// refused, with the save's codes; nothing is called nor notified.
func TestProbeValidatedLikeASave(t *testing.T) {
	var notices []string
	h := probeHandler(&notices)
	rec, _ := runProbe(t, h, aiConnectionPayload{Provider: "openai", BaseURL: "https://api.invalid"}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codeAIKeyRequired) {
		t.Errorf("no key: %d %s", rec.Code, rec.Body.String())
	}
	headers := []aiHeaderPayload{{Name: "Authorization", Value: "x"}}
	rec, _ = runProbe(t, h, aiConnectionPayload{Provider: "openai", BaseURL: "https://api.invalid", Token: "k",
		Headers: &headers}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codeAIHeaderReserved) {
		t.Errorf("reserved header: %d %s", rec.Code, rec.Body.String())
	}
	if len(notices) != 0 {
		t.Errorf("notified: %v", notices)
	}
}

// A provider failure is a 200 with ok=false, logged and notified with the
// who/name/provider/endpoint/code/body, never a secret.
func TestProbeFailureNotifiedWithoutSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"key ` + storedKey + ` and ` + storedHeader + ` refused"}`))
	}))
	defer server.Close()

	var notices []string
	stored := &models.AIConnection{ID: "c1", Provider: "openai", BaseURL: server.URL, Token: storedKey,
		Headers: []models.AIHeader{{Name: "X-Tenant", Value: storedHeader, HasValue: true}}}
	rec, result := runProbe(t, probeHandler(&notices), aiConnectionPayload{Name: "my-sub", Provider: "openai",
		BaseURL: server.URL}, stored)
	if rec.Code != http.StatusOK || result.OK || result.HTTPCode == nil || *result.HTTPCode != 403 || result.Step != ai.ProbeStepModel {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if len(notices) != 1 {
		t.Fatalf("notices = %v", notices)
	}
	notice := notices[0]
	for _, want := range []string{"my-sub", "openai", server.URL + "/chat/completions", "403", "refused"} {
		if !strings.Contains(notice, want) {
			t.Errorf("notice lacks %q: %s", want, notice)
		}
	}
	if strings.Contains(notice, storedKey) || strings.Contains(notice, storedHeader) || strings.Contains(notice, "<API key>") {
		t.Errorf("notice leaks: %s", notice)
	}
}

// An OIDC failure at the model step: the notice never carries the Bearer
// (the response does, in the request object only).
func TestProbeOIDCNoticeWithoutBearer(t *testing.T) {
	keyPEM := testPEM(t)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad token ` + strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") + `"}`))
	}))
	defer gateway.Close()

	var notices []string
	empty := ""
	provider := models.AIProvider{Name: models.AIFormatLiteLLMOIDC, Format: models.AIFormatLiteLLMOIDC}
	rec := httptest.NewRecorder()
	probeHandler(&notices).probe(rec, httptest.NewRequest(http.MethodPost, "/", nil), provider, aiConnectionPayload{
		Provider: models.AIFormatLiteLLMOIDC, BaseURL: gateway.URL, Model: "m", TokenURL: &empty,
		Credentials: keyPEM, ClientID: "client", KeyID: "kid",
	}, nil)
	var result ai.ProbeResult
	_ = json.Unmarshal(rec.Body.Bytes(), &result)
	if result.OK || result.Request == nil {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	bearer := strings.TrimPrefix(result.Request.Headers["Authorization"], "Bearer ")
	if strings.Count(bearer, ".") != 2 || result.Request.BearerExpiresAt == "" {
		t.Fatalf("bearer in clear expected: %v", result.Request)
	}
	if strings.Contains(result.Body, bearer) {
		t.Errorf("the body carries the Bearer: %s", result.Body)
	}
	if len(notices) != 1 || strings.Contains(notices[0], bearer) || strings.Contains(notices[0], "PRIVATE KEY") {
		t.Errorf("notices = %v", notices)
	}
}

// A refused save is notified with its code and body, the payload's secrets
// masked; a successful one is not.
func TestSaveFailureNotice(t *testing.T) {
	var notices []string
	h := probeHandler(&notices)
	r := httptest.NewRequest(http.MethodPost, "/v1/ai/connections", nil)
	headers := []aiHeaderPayload{{Name: "Authorization", Value: "header-secret-value"}}
	p := aiConnectionPayload{Name: "sub", Provider: "openai", BaseURL: "https://api.example.com", Token: "sk-payload-secret",
		Headers: &headers}

	capture := &saveCapture{ResponseWriter: httptest.NewRecorder()}
	writeError(capture, http.StatusBadRequest, "refused sk-payload-secret header-secret-value", codeAIHeaderReserved)
	h.noticeSaveFailure(r, "create", p, capture)
	if len(notices) != 1 {
		t.Fatalf("notices = %v", notices)
	}
	for _, want := range []string{"create", "sub", "openai", "https://api.example.com", "400", codeAIHeaderReserved} {
		if !strings.Contains(notices[0], want) {
			t.Errorf("notice lacks %q: %s", want, notices[0])
		}
	}
	if strings.Contains(notices[0], "sk-payload-secret") || strings.Contains(notices[0], "header-secret-value") {
		t.Errorf("notice leaks: %s", notices[0])
	}

	ok := &saveCapture{ResponseWriter: httptest.NewRecorder()}
	writeJSON(ok, http.StatusCreated, map[string]string{"id": "x"})
	h.noticeSaveFailure(r, "create", p, ok)
	if len(notices) != 1 {
		t.Errorf("a success was notified: %v", notices)
	}
}

func testPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}
