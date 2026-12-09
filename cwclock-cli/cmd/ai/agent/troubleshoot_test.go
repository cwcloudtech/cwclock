package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// --- pure functions ---

func TestMaskRequest(t *testing.T) {
	header := http.Header{}
	header.Set("Authorization", "Bearer sk-live-123456")
	header.Set("X-Api-Key", "anthropic-key-1")
	header.Set("X-Tenant", "tenant-secret")
	header.Set("Content-Type", "application/json")
	body := `{"model":"gpt-4o","max_tokens":10,"api_key":"in-body-key","messages":[{"role":"tool",` +
		`"content":"{\"access_token\":\"nested-token\",\"name\":\"ok\"}"}],"note":"uses sk-live-123456",` +
		`"auth":"Bearer abcdefghijklmnop"}`
	secrets := collectSecrets(header, "sk-live-123456", "tenant-secret")
	got := maskRequest("POST", "https://u:p@gw.example.com/v1/models/m:generateContent?key=AIza-secret&alt=json",
		header, []byte(body), false, []string{"X-Tenant"}, secrets)

	want := map[string]string{"Authorization": "Bearer *******", "X-Api-Key": "*******", "X-Tenant": "*******",
		"Content-Type": "application/json"}
	for name, value := range want {
		if got.Headers[name] != value {
			t.Errorf("header %s = %q, want %q", name, got.Headers[name], value)
		}
	}
	if strings.Contains(got.URL, "AIza-secret") || !strings.Contains(got.URL, "key=*******&alt=json") ||
		strings.Contains(got.URL, "u:p@") {
		t.Errorf("url = %q", got.URL)
	}
	for _, leaked := range []string{"in-body-key", "nested-token", "sk-live-123456", "abcdefghijklmnop"} {
		if strings.Contains(got.Body, leaked) {
			t.Errorf("body leaks %q: %s", leaked, got.Body)
		}
	}
	for _, kept := range []string{`"model":"gpt-4o"`, `"max_tokens":10`, `\"name\":\"ok\"`, `"api_key":"*******"`,
		`\"access_token\":\"*******\"`, "Bearer *******"} {
		if !strings.Contains(got.Body, kept) {
			t.Errorf("body misses %q: %s", kept, got.Body)
		}
	}
	if got.Form != nil {
		t.Errorf("form on a model request: %v", got.Form)
	}

	form := "grant_type=client_credentials&client_assertion=eyJ.payload.sig&scope=a+b"
	token := maskRequest("POST", "https://idp.example.com/token", http.Header{"Content-Type": {"application/x-www-form-urlencoded"}},
		[]byte(form), true, nil, collectSecrets(nil, "eyJ.payload.sig"))
	if token.Body != "grant_type=client_credentials&client_assertion=*******&scope=a+b" {
		t.Errorf("token body = %q", token.Body)
	}
	if token.Form["client_assertion"] != MaskedSecret || token.Form["grant_type"] != "client_credentials" || token.Form["scope"] != "a b" {
		t.Errorf("token form = %v", token.Form)
	}
}

func TestSecretName(t *testing.T) {
	for _, name := range []string{"api_key", "apiKey", "token", "access_token", "x-auth-token", "password", "client_secret",
		"Authorization", "client_assertion", "key"} {
		if !secretName(name) {
			t.Errorf("%s should be a secret", name)
		}
	}
	for _, name := range []string{"model", "max_tokens", "messages", "name", "tool_call_id"} {
		if secretName(name) {
			t.Errorf("%s should not be a secret", name)
		}
	}
}

func TestCurlAndRaw(t *testing.T) {
	r := &ReproduceRequest{Method: "POST", URL: "https://api.example.com/v1/chat/completions",
		Headers: map[string]string{"Content-Type": "application/json", "Authorization": "Bearer *******"},
		Body:    `{"content":"it's"}`}
	wantCurl := "curl -X POST 'https://api.example.com/v1/chat/completions' \\\n" +
		"  -H 'Authorization: Bearer *******' \\\n" +
		"  -H 'Content-Type: application/json' \\\n" +
		`  --data-raw '{"content":"it'\''s"}'`
	if got := CurlCommand(r); got != wantCurl {
		t.Errorf("curl =\n%s\nwant\n%s", got, wantCurl)
	}
	wantRaw := "POST https://api.example.com/v1/chat/completions\nAuthorization: Bearer *******\n" +
		"Content-Type: application/json\n\n" + `{"content":"it's"}`
	if got := RawRequest(r); got != wantRaw {
		t.Errorf("raw =\n%s", got)
	}
	if CurlCommand(nil) != "" || RawRequest(nil) != "" {
		t.Error("nil request should render nothing")
	}
}

func TestFormatProviderError(t *testing.T) {
	e := &ProviderError{Message: "boom", HTTPCode: 429, Endpoint: "https://api.example.com/v1/chat/completions",
		Step: StepModel, Body: `{"error":{"message":"Rate limit"}}`,
		Request: &ReproduceRequest{Method: "POST", URL: "https://api.example.com/v1/chat/completions", Body: "{}"}}
	out := FormatProviderError(e)
	for _, want := range []string{"HTTP code: 429", "Endpoint: https://api.example.com/v1/chat/completions",
		"Step: model", "Response body:\n{\n  \"error\": {\n    \"message\": \"Rate limit\"", "masked as *******",
		"curl -X POST 'https://api.example.com/v1/chat/completions'"} {
		if !strings.Contains(out, want) {
			t.Errorf("details miss %q:\n%s", want, out)
		}
	}
	network := FormatProviderError(&ProviderError{Step: StepModel, Body: "dial tcp: refused"})
	if !strings.Contains(network, "HTTP code: none") || !strings.Contains(network, "Error:\ndial tcp: refused") ||
		strings.Contains(network, "curl") {
		t.Errorf("network details:\n%s", network)
	}
}

// --- provider failures on fake providers ---

func providerFailure(t *testing.T, err error) *ProviderError {
	t.Helper()
	var failure *ProviderError
	if !errors.As(err, &failure) {
		t.Fatalf("not a provider error: %v", err)
	}
	return failure
}

func assertNoLeak(t *testing.T, what string, value any, secrets ...string) {
	t.Helper()
	raw, _ := json.Marshal(value)
	text := string(raw) + fmt.Sprint(value)
	for _, secret := range secrets {
		if strings.Contains(text, secret) {
			t.Errorf("%s leaks %q: %s", what, secret, raw)
		}
	}
}

// A model error: the HTTP code, endpoint, step, body (masked), and the request
// as sent with the API key, the additional headers' values and the tools
// payload's secrets masked.
func TestModelErrorDetails(t *testing.T) {
	const apiKey, tenant = "sk-openai-secret-1", "tenant-value-42"
	t.Setenv(additionalHeadersEnv, `{"X-Tenant":"`+tenant+`"}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached for ` + apiKey + `"}}`))
	}))
	defer srv.Close()
	agent := NewLLMAgent("", "gpt-4o", "openai")
	agent.apiKey, agent.providerBaseUrl, agent.httpClient = apiKey, srv.URL, srv.Client()

	req := OpenAIChatCompletionRequest{Model: "gpt-4o",
		Messages: []OpenAIMessage{{Role: "user", Content: `tool result {"api_key":"tool-key-123","x-auth-token":"tool-tok-456"}`}},
		Tools: []OpenAITool{{Type: "function", Function: OpenAIFunctionTool{Name: "run_cwclock_command",
			Description: "run", Parameters: map[string]any{"type": "object", "properties": map[string]any{},
				"default_token": "schema-secret-789"}}}}}
	_, err := agent.callOpenAI(context.Background(), req)
	failure := providerFailure(t, err)
	if failure.HTTPCode != 429 || failure.Step != StepModel || failure.Endpoint != srv.URL+"/chat/completions" {
		t.Errorf("upstream = %d %s %s", failure.HTTPCode, failure.Step, failure.Endpoint)
	}
	if !strings.Contains(failure.Body, "Rate limit reached for *******") || failure.TokenRequest != nil {
		t.Errorf("body = %s", failure.Body)
	}
	r := failure.Request
	if r == nil || r.Method != "POST" || r.URL != srv.URL+"/chat/completions" ||
		r.Headers["Authorization"] != "Bearer *******" || r.Headers["X-Tenant"] != MaskedSecret ||
		r.Headers["Content-Type"] != "application/json" {
		t.Fatalf("request = %+v", r)
	}
	if !strings.Contains(r.Body, `"run_cwclock_command"`) || !strings.Contains(r.Body, `"model":"gpt-4o"`) {
		t.Errorf("request body = %s", r.Body)
	}
	assertNoLeak(t, "details", failure, apiKey, tenant, "tool-key-123", "tool-tok-456", "schema-secret-789")
	assertNoLeak(t, "error", err.Error(), apiKey)
	if !strings.Contains(err.Error(), "OpenAI API error") {
		t.Errorf("message = %v", err)
	}
	if curl := CurlCommand(r); strings.Contains(curl, apiKey) || !strings.Contains(curl, "-H 'Authorization: Bearer *******'") {
		t.Errorf("curl = %s", curl)
	}
}

// Anthropic: x-api-key masked, anthropic-version kept.
func TestAnthropicErrorDetails(t *testing.T) {
	const apiKey = "sk-ant-secret-1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"bad"}}`))
	}))
	defer srv.Close()
	agent := &LLMAgent{provider: "anthropic", apiKey: apiKey, providerBaseUrl: srv.URL, httpClient: srv.Client()}
	_, err := agent.callClaude(context.Background(), ClaudeRequest{Model: "claude", MaxTokens: 5,
		Messages: []ClaudeMessage{{Role: "user", Content: "hi"}}})
	failure := providerFailure(t, err)
	if failure.HTTPCode != 400 || failure.Request.Headers["X-Api-Key"] != MaskedSecret ||
		failure.Request.Headers["Anthropic-Version"] != "2023-06-01" {
		t.Errorf("failure = %+v", failure.Request)
	}
	assertNoLeak(t, "details", failure, apiKey)
}

// Gemini: the ?key= of the URL is masked in the endpoint and the request.
func TestGeminiKeyMasked(t *testing.T) {
	const apiKey = "AIza-gemini-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":403,"message":"API key not valid"}}`))
	}))
	defer srv.Close()
	agent := &LLMAgent{provider: "google", modelName: "gemini-2.5-flash", apiKey: apiKey, providerBaseUrl: srv.URL,
		httpClient: srv.Client()}
	_, err := agent.callGemini(context.Background(), GeminiGenerateContentRequest{
		Contents: []GeminiContent{{Role: "user", Parts: []GeminiPart{{Text: "hi"}}}}})
	failure := providerFailure(t, err)
	want := srv.URL + "/models/gemini-2.5-flash:generateContent?key=*******"
	if failure.HTTPCode != 403 || failure.Endpoint != want || failure.Request.URL != want {
		t.Errorf("endpoint = %s, url = %s", failure.Endpoint, failure.Request.URL)
	}
	assertNoLeak(t, "details", failure, apiKey)
	assertNoLeak(t, "error", err.Error(), apiKey)
}

// A network error: no HTTP code, the error as body, the request still there,
// the key masked in the error (Go's error quotes the URL).
func TestNetworkErrorDetails(t *testing.T) {
	const apiKey = "AIza-gemini-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	base := srv.URL
	srv.Close()
	agent := &LLMAgent{provider: "google", modelName: "m", apiKey: apiKey, providerBaseUrl: base, httpClient: &http.Client{}}
	_, err := agent.callGemini(context.Background(), GeminiGenerateContentRequest{})
	failure := providerFailure(t, err)
	if failure.HTTPCode != 0 || failure.Upstream().HTTPCode != nil || failure.Body == "" || failure.Request == nil {
		t.Errorf("failure = %+v", failure)
	}
	raw, _ := json.Marshal(failure.Upstream())
	if strings.Contains(string(raw), "http_code") {
		t.Errorf("upstream = %s", raw)
	}
	assertNoLeak(t, "details", failure, apiKey)
	assertNoLeak(t, "error", err.Error(), apiKey)

	openai := &LLMAgent{provider: "openai", apiKey: "sk-x-secret", providerBaseUrl: base, httpClient: &http.Client{}}
	_, err = openai.callOpenAI(context.Background(), OpenAIChatCompletionRequest{Model: "m"})
	if f := providerFailure(t, err); f.HTTPCode != 0 || f.Request.Headers["Authorization"] != "Bearer *******" ||
		!strings.HasPrefix(err.Error(), "failed to call OpenAI API: ") {
		t.Errorf("openai network: %v %+v", err, f)
	}
}

// CWCloud: a ko on a 2xx or a 424 is a provider failure, X-Auth-Token masked.
func TestCwcloudErrorDetails(t *testing.T) {
	const apiKey = "cwcloud-key-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusFailedDependency)
		_, _ = w.Write([]byte(`{"status":"ko","error":"upstream failed","upstream":{"http_code":500,"source":"openai","body":"oops"}}`))
	}))
	defer srv.Close()
	agent := &LLMAgent{provider: "cwcloud", modelName: "m", apiKey: apiKey, providerBaseUrl: srv.URL, httpClient: srv.Client()}
	_, err := agent.callCwcloud(context.Background(), CwcloudRequest{Adapter: "m", Tools: []CwcloudTool{}})
	failure := providerFailure(t, err)
	if failure.HTTPCode != 424 || failure.Request.Headers["X-Auth-Token"] != MaskedSecret ||
		!strings.Contains(err.Error(), "upstream failed") || !strings.Contains(failure.Body, `"source":"openai"`) {
		t.Errorf("failure = %v %+v", err, failure)
	}
	assertNoLeak(t, "details", failure, apiKey)
}

// The OIDC token endpoint fails: token_request (form with the assertion
// masked) instead of request, step token.
func TestOIDCTokenErrorDetails(t *testing.T) {
	_, bundle := testOIDCBundle(t, "secret")
	var assertion string
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		assertion = r.Form.Get("client_assertion")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"bad assertion ` + assertion + `"}`))
	}))
	defer idp.Close()
	auth, err := newOIDCAuth(oidcSettings{TokenURL: idp.URL + "/token", Credentials: testOIDCJSON(bundle, nil), Scopes: "litellm"})
	if err != nil {
		t.Fatal(err)
	}
	agent := &LLMAgent{provider: providerLiteLLMOIDC, standard: oidcStandardOpenAI, oidc: auth,
		httpClient: &http.Client{}, providerBaseUrl: "http://127.0.0.1:1/v1", modelName: "m"}
	_, err = agent.callOpenAI(context.Background(), OpenAIChatCompletionRequest{Model: "m"})
	failure := providerFailure(t, err)
	if failure.Step != StepToken || failure.HTTPCode != 401 || failure.Endpoint != idp.URL+"/token" ||
		failure.Request != nil || failure.TokenRequest == nil || failure.Reproduce() != failure.TokenRequest {
		t.Fatalf("failure = %+v", failure)
	}
	tr := failure.TokenRequest
	if tr.Form["client_assertion"] != MaskedSecret || tr.Form["grant_type"] != "client_credentials" ||
		tr.Form["scope"] != "litellm" || !strings.Contains(tr.Body, "client_assertion=*******") ||
		tr.Headers["Content-Type"] != "application/x-www-form-urlencoded" {
		t.Errorf("token request = %+v", tr)
	}
	if assertion == "" {
		t.Fatal("no assertion sent")
	}
	assertNoLeak(t, "details", failure, assertion)
	assertNoLeak(t, "error", err.Error(), assertion)
	if !strings.Contains(err.Error(), "OIDC token endpoint error (http 401)") {
		t.Errorf("message = %v", err)
	}
}

// The 401 retry still works, and when the retried call fails too the details
// are the retried request's, the fresh Bearer masked.
func TestOIDCRetryThenFailureDetails(t *testing.T) {
	_, bundle := testOIDCBundle(t, "secret")
	tokens := 0
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokens++
		_, _ = fmt.Fprintf(w, `{"access_token":"access-token-%d","expires_in":3600}`, tokens)
	}))
	defer idp.Close()
	calls := 0
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"token ` + strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") + ` rejected"}`))
	}))
	defer gw.Close()
	auth, err := newOIDCAuth(oidcSettings{TokenURL: idp.URL, Credentials: testOIDCJSON(bundle, nil)})
	if err != nil {
		t.Fatal(err)
	}
	agent := &LLMAgent{provider: providerLiteLLMOIDC, standard: oidcStandardAnthropic, oidc: auth,
		httpClient: &http.Client{}, providerBaseUrl: oidcBaseURL(gw.URL), modelName: "m"}
	_, err = agent.callClaude(context.Background(), ClaudeRequest{Model: "m", MaxTokens: 10})
	failure := providerFailure(t, err)
	if tokens != 2 || calls != 2 || failure.HTTPCode != 401 || failure.Step != StepModel ||
		failure.Request.Headers["Authorization"] != "Bearer *******" {
		t.Errorf("tokens = %d, calls = %d, failure = %+v", tokens, calls, failure)
	}
	if !strings.Contains(failure.Body, "token ******* rejected") {
		t.Errorf("body = %s", failure.Body)
	}
	assertNoLeak(t, "details", failure, "access-token-1", "access-token-2")
}

// A failure that isn't the provider's has no details.
func TestNonProviderFailureHasNoDetails(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var failure *ProviderError
	agent := &LLMAgent{provider: "openai", httpClient: &http.Client{}, providerBaseUrl: "http://127.0.0.1:1"}
	if _, err := agent.callOpenAI(context.Background(), OpenAIChatCompletionRequest{Model: "m"}); err == nil || errors.As(err, &failure) {
		t.Errorf("missing key: %v", err)
	}
	if _, err := NewLLMAgent("", "m", "openai").ProcessConversation(nil, AgentSettings{}); err == nil || errors.As(err, &failure) {
		t.Errorf("no credentials: %v", err)
	}
	t.Setenv(additionalHeadersEnv, `{"Authorization":"x"}`)
	broken := NewLLMAgent("", "m", "openai")
	broken.apiKey = "sk"
	if _, err := broken.callOpenAI(context.Background(), OpenAIChatCompletionRequest{Model: "m"}); err == nil || errors.As(err, &failure) {
		t.Errorf("invalid headers: %v", err)
	}
}
