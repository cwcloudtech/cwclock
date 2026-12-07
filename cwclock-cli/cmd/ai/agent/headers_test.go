package agent

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"crypto"
)

func TestParseAdditionalHeaders(t *testing.T) {
	headers, err := parseAdditionalHeaders(`{"X-Gateway-Key":"abc","X-Tenant":"comwork"}`)
	if err != nil || len(headers) != 2 || headers[0].name != "X-Gateway-Key" || headers[1].value != "comwork" {
		t.Fatalf("valid: %+v %v", headers, err)
	}
	for _, blank := range []string{"", "   "} {
		if headers, err := parseAdditionalHeaders(blank); err != nil || headers != nil {
			t.Errorf("blank %q: %+v %v", blank, headers, err)
		}
	}
	many := map[string]string{}
	for i := 0; i <= maxAdditionalHeaders; i++ {
		many[fmt.Sprintf("X-H%d", i)] = "v"
	}
	tooMany, _ := json.Marshal(many)
	bad := []string{
		`{"X-Tenant":"s3cr3t-value"`,                 // invalid JSON
		`["X-Tenant"]`,                               // not an object
		`null`,                                       // not an object
		`{"X-Tenant":42}`,                            // not a string
		`{"X Tenant":"s3cr3t-value"}`,                // invalid name
		`{"":"s3cr3t-value"}`,                        // empty name
		`{"X-Api-Key":"s3cr3t-value"}`,               // protected
		`{"authorization":"s3cr3t-value"}`,           // protected
		`{"X-GOOG-API-KEY":"s3cr3t-value"}`,          // protected
		`{"Anthropic-Version":"s3cr3t-value"}`,       // protected
		`{"content-type":"s3cr3t-value"}`,            // protected
		`{"Accept":"s3cr3t-value"}`,                  // protected
		`{"x-auth-token":"s3cr3t-value"}`,            // protected
		`{"X-Tenant":"a","x-tenant":"s3cr3t-value"}`, // duplicate
		`{"X-Tenant":"s3cr3t-value\r\nX-B: 1"}`,      // CR/LF
		string(tooMany),
	}
	for _, raw := range bad {
		_, err := parseAdditionalHeaders(raw)
		if err == nil {
			t.Errorf("accepted %s", raw)
			continue
		}
		if !strings.HasPrefix(err.Error(), additionalHeadersEnv+": ") {
			t.Errorf("error does not name the variable: %v", err)
		}
		if strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("error leaks a value: %v", err)
		}
	}
}

// The extra headers reach the provider on every path, the CLI's own headers
// win, and an invalid variable fails the AI call naming the variable.
func TestAdditionalHeadersSent(t *testing.T) {
	t.Setenv(additionalHeadersEnv, `{"X-Tenant":"comwork"}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tenant") != "comwork" {
			t.Errorf("%s: X-Tenant = %q", r.URL.Path, r.Header.Get("X-Tenant"))
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			if r.Header.Get("Authorization") != "Bearer sk" {
				t.Errorf("openai auth = %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/messages"):
			if r.Header.Get("x-api-key") != "sk" {
				t.Errorf("anthropic key = %q", r.Header.Get("x-api-key"))
			}
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
		case strings.Contains(r.URL.Path, ":generateContent"):
			_, _ = w.Write([]byte(`{"candidates":[]}`))
		default: // cwcloud
			if r.Header.Get("X-Auth-Token") != "sk" {
				t.Errorf("cwcloud token = %q", r.Header.Get("X-Auth-Token"))
			}
			_, _ = w.Write([]byte(`{"status":"ok","response":"ok"}`))
		}
	}))
	defer srv.Close()

	agent := NewLLMAgent("", "m", "openai")
	agent.apiKey, agent.providerBaseUrl = "sk", srv.URL
	ctx := context.Background()
	if _, err := agent.callOpenAI(ctx, OpenAIChatCompletionRequest{Model: "m"}); err != nil {
		t.Errorf("openai: %v", err)
	}
	if _, err := agent.callClaude(ctx, ClaudeRequest{Model: "m"}); err != nil {
		t.Errorf("anthropic: %v", err)
	}
	if _, err := agent.callGemini(ctx, GeminiGenerateContentRequest{}); err != nil {
		t.Errorf("gemini: %v", err)
	}
	if _, err := agent.callCwcloud(ctx, CwcloudRequest{}); err != nil {
		t.Errorf("cwcloud: %v", err)
	}

	// A protected name smuggled past parsing is still not applied.
	agent.extraHeaders = append(agent.extraHeaders, extraHeader{name: "Authorization", value: "Bearer evil"})
	if _, err := agent.callOpenAI(ctx, OpenAIChatCompletionRequest{Model: "m"}); err != nil {
		t.Errorf("openai (protected): %v", err)
	}

	t.Setenv(additionalHeadersEnv, `{"X-Api-Key":"s3cr3t"}`)
	broken := NewLLMAgent("", "m", "openai")
	broken.apiKey, broken.providerBaseUrl = "sk", srv.URL
	_, err := broken.callOpenAI(ctx, OpenAIChatCompletionRequest{Model: "m"})
	if err == nil || !strings.Contains(err.Error(), additionalHeadersEnv) || strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("invalid variable: %v", err)
	}
}

// Without a token URL: no token request, the signed JWT (aud = base URL,
// scope claim) is the Bearer, cached, re-signed once on a 401. The extra
// headers go to the gateway; the token endpoint (when set) never sees them.
func TestOIDCDirectJWTAndHeaders(t *testing.T) {
	key, bundle := testOIDCBundle(t, "secret")
	var bearers []string
	calls := 0
	var gwURL string
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		bearers = append(bearers, bearer)
		claims := verifyRS256(t, bearer, &key.PublicKey)
		if claims["aud"] != gwURL || claims["iss"] != "client-1" || claims["sub"] != "client-1" ||
			claims["scope"] != "llm.read llm.write" || claims["exp"].(float64)-claims["iat"].(float64) != 300 {
			t.Errorf("claims = %v", claims)
		}
		if r.Header.Get("X-Tenant") != "comwork" {
			t.Errorf("X-Tenant missing on the gateway")
		}
		if calls == 2 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer gw.Close()
	gwURL = gw.URL

	auth, err := newOIDCAuth(oidcSettings{Audience: gw.URL + "/", Credentials: testOIDCJSON(bundle, nil),
		Scopes: "llm.read,llm.write"})
	if err != nil {
		t.Fatal(err)
	}
	agent := &LLMAgent{provider: providerLiteLLMOIDC, standard: oidcStandardOpenAI, oidc: auth,
		httpClient: &http.Client{}, providerBaseUrl: oidcBaseURL(gw.URL), modelName: "m",
		extraHeaders: []extraHeader{{name: "X-Tenant", value: "comwork"}}}
	for i := 0; i < 2; i++ {
		if _, err := agent.callOpenAI(context.Background(), OpenAIChatCompletionRequest{Model: "m"}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if calls != 3 || bearers[0] != bearers[1] || bearers[1] == bearers[2] {
		t.Errorf("calls = %d; cached then re-signed bearers expected", calls)
	}

	// With a token URL, the token endpoint never gets the extra headers.
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tenant") != "" {
			t.Errorf("the extra header reached the token endpoint")
		}
		_, _ = w.Write([]byte(`{"access_token":"at","expires_in":3600}`))
	}))
	defer idp.Close()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at" || r.Header.Get("X-Tenant") != "comwork" {
			t.Errorf("gateway headers = %v", r.Header)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer plain.Close()
	if agent.oidc, err = newOIDCAuth(oidcSettings{TokenURL: idp.URL, Credentials: testOIDCJSON(bundle, nil)}); err != nil {
		t.Fatal(err)
	}
	agent.providerBaseUrl = oidcBaseURL(plain.URL)
	if _, err := agent.callOpenAI(context.Background(), OpenAIChatCompletionRequest{Model: "m"}); err != nil {
		t.Fatal(err)
	}

	// No token URL and no usable base URL: refused.
	if _, err := newOIDCAuth(oidcSettings{Credentials: testOIDCJSON(bundle, nil)}); err == nil {
		t.Error("no token URL and no base URL accepted")
	}
}

func verifyRS256(t *testing.T, token string, key *rsa.PublicKey) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT")
	}
	enc := base64.RawURLEncoding
	sig, _ := enc.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("signature: %v", err)
	}
	var header map[string]string
	raw, _ := enc.DecodeString(parts[0])
	_ = json.Unmarshal(raw, &header)
	if header["alg"] != "RS256" || header["kid"] != "kid-1" {
		t.Errorf("header = %v", header)
	}
	var claims map[string]any
	raw, _ = enc.DecodeString(parts[1])
	_ = json.Unmarshal(raw, &claims)
	if exp, ok := claims["exp"].(float64); !ok || int64(exp) <= time.Now().Unix() {
		t.Errorf("exp = %v", claims["exp"])
	}
	return claims
}
