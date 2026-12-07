package ai

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"software.sslmate.com/src/go-pkcs12"

	"cwclock-api/internal/models"
)

// testP12 generates a throwaway RSA key and self-signed certificate, bundled.
func testP12(t *testing.T, password string) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test-client"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	bundle, err := pkcs12.Modern.Encode(key, cert, nil, password)
	if err != nil {
		t.Fatal(err)
	}
	return key, bundle
}

func credentialsJSON(t *testing.T, bundle []byte, extra map[string]string) string {
	t.Helper()
	doc := map[string]string{
		"client_id": "client-1", "kid": "kid-1", "password": "secret\n",
		"pkcs12": base64.StdEncoding.EncodeToString(bundle), "uid": "not-the-client-id",
	}
	for k, v := range extra {
		doc[k] = v
	}
	raw, _ := json.Marshal(doc)
	return string(raw)
}

func TestDetectOIDCCredentials(t *testing.T) {
	key, bundle := testP12(t, "secret")
	jsonDoc := credentialsJSON(t, bundle, nil)
	p12 := base64.StdEncoding.EncodeToString(bundle)
	wrapped := ""
	for i := 0; i < len(p12); i += 64 {
		end := min(i+64, len(p12))
		wrapped += p12[i:end] + "\n"
	}
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}))

	cases := map[string]string{
		jsonDoc: OIDCCredentialsJSON,
		base64.StdEncoding.EncodeToString([]byte(jsonDoc)):    OIDCCredentialsJSON,
		base64.RawStdEncoding.EncodeToString([]byte(jsonDoc)): OIDCCredentialsJSON,
		p12:     OIDCCredentialsP12,
		wrapped: OIDCCredentialsP12,
		base64.StdEncoding.EncodeToString([]byte(p12)): OIDCCredentialsP12, // base64 twice
		pemKey: OIDCCredentialsPEM,
		base64.StdEncoding.EncodeToString([]byte(pemKey)): OIDCCredentialsPEM,
	}
	for in, want := range cases {
		got, err := DetectOIDCCredentials("  " + in + "  ")
		if err != nil || got != want {
			t.Errorf("DetectOIDCCredentials(%.30q...) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "not credentials at all!", base64.StdEncoding.EncodeToString([]byte("hello"))} {
		if _, err := DetectOIDCCredentials(bad); !errors.As(err, new(ErrOIDCCredentials)) {
			t.Errorf("DetectOIDCCredentials(%q) err = %v, want ErrOIDCCredentials", bad, err)
		}
	}
}

func TestResolveOIDC(t *testing.T) {
	_, bundle := testP12(t, "secret")
	const tokenURL = "https://idp.example.com/oauth2/token"

	// JSON: client_id/kid/password/scope from the document; uid ignored; the
	// password with its trailing newline still opens the bundle.
	signer, kind, err := resolveOIDC(OIDCSettings{TokenURL: tokenURL,
		Credentials: credentialsJSON(t, bundle, map[string]string{"scope": "a,b"})})
	if err != nil || kind != OIDCCredentialsJSON {
		t.Fatalf("json: %v %q", err, kind)
	}
	if signer.clientID != "client-1" || signer.keyID != "kid-1" || strings.Join(signer.scopes, " ") != "a b" {
		t.Errorf("json signer = %+v", signer)
	}
	// The separate settings win over the JSON.
	signer, _, err = resolveOIDC(OIDCSettings{TokenURL: tokenURL, ClientID: "c2", KeyID: "k2", Scopes: "x",
		Credentials: credentialsJSON(t, bundle, map[string]string{"scope": "a"})})
	if err != nil || signer.clientID != "c2" || signer.keyID != "k2" || strings.Join(signer.scopes, " ") != "x" {
		t.Errorf("override: %v %+v", err, signer)
	}
	// No client_id anywhere: uid is never used.
	_, _, err = resolveOIDC(OIDCSettings{TokenURL: tokenURL,
		Credentials: credentialsJSON(t, bundle, map[string]string{"client_id": ""})})
	if err == nil || !strings.Contains(err.Error(), "client ID") {
		t.Errorf("missing client id: %v", err)
	}
	// Bare P12: IDs and password from the settings.
	p12 := base64.StdEncoding.EncodeToString(bundle)
	if _, kind, err = resolveOIDC(OIDCSettings{TokenURL: tokenURL, Credentials: p12,
		ClientID: "c", KeyID: "k", Password: " secret "}); err != nil || kind != OIDCCredentialsP12 {
		t.Errorf("p12: %v %q", err, kind)
	}
	if _, _, err = resolveOIDC(OIDCSettings{TokenURL: tokenURL, Credentials: p12,
		ClientID: "c", KeyID: "k", Password: "wrong"}); err == nil || !strings.Contains(err.Error(), "password") {
		t.Errorf("wrong password: %v", err)
	}
	if _, _, err = resolveOIDC(OIDCSettings{TokenURL: "nope", Credentials: p12,
		ClientID: "c", KeyID: "k", Password: "secret"}); err == nil {
		t.Error("invalid token URL accepted")
	}
}

func TestOIDCAssertionClaims(t *testing.T) {
	key, bundle := testP12(t, "secret")
	signer, _, err := resolveOIDC(OIDCSettings{TokenURL: "https://idp.example.com/token",
		Credentials: credentialsJSON(t, bundle, nil)})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	signed, err := signer.assertion(now)
	if err != nil {
		t.Fatal(err)
	}
	claims := jwt.RegisteredClaims{}
	parsed, err := jwt.ParseWithClaims(signed, &claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		jwt.WithValidMethods([]string{"RS256"}))
	if err != nil || !parsed.Valid {
		t.Fatalf("assertion does not verify: %v", err)
	}
	if parsed.Header["kid"] != "kid-1" || claims.Issuer != "client-1" || claims.Subject != "client-1" ||
		len(claims.Audience) != 1 || claims.Audience[0] != "https://idp.example.com/token" || len(claims.ID) != 32 {
		t.Errorf("claims = %+v header = %v", claims, parsed.Header)
	}
	if !claims.IssuedAt.Equal(now) || !claims.NotBefore.Equal(now) || !claims.ExpiresAt.Equal(now.Add(5*time.Minute)) {
		t.Errorf("times = %v %v %v", claims.IssuedAt, claims.NotBefore, claims.ExpiresAt)
	}
}

func TestOIDCEndpoint(t *testing.T) {
	cases := []struct{ base, standard, want string }{
		{"https://llm.example.com", models.AIStandardOpenAI, "https://llm.example.com/v1/chat/completions"},
		{"https://llm.example.com/", models.AIStandardOpenAI, "https://llm.example.com/v1/chat/completions"},
		{"https://llm.example.com/v1", models.AIStandardOpenAI, "https://llm.example.com/v1/chat/completions"},
		{"https://llm.example.com/v1/", models.AIStandardAnthropic, "https://llm.example.com/v1/messages"},
		{"https://llm.example.com", models.AIStandardAnthropic, "https://llm.example.com/v1/messages"},
	}
	for _, c := range cases {
		if got := OIDCEndpoint(c.base, c.standard); got != c.want {
			t.Errorf("OIDCEndpoint(%q, %q) = %q, want %q", c.base, c.standard, got, c.want)
		}
	}
}

// TestAskOIDC runs the whole flow against fakes: token request shape, Bearer on
// the gateway, the Anthropic header, the token cached, and a 401 retried once
// with a fresh token.
func TestAskOIDC(t *testing.T) {
	_, bundle := testP12(t, "secret")
	var tokens, calls atomic.Int32
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_assertion_type") != oidcAssertionType ||
			r.Form.Get("client_assertion") == "" || r.Form.Has("scope") {
			t.Errorf("token form = %v", r.Form)
		}
		n := tokens.Add(1)
		_, _ = w.Write([]byte(`{"access_token":"at-` + string(rune('0'+n)) + `","expires_in":3600}`))
	}))
	defer idp.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 2 { // the first anthropic call: refuse the token once
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			if r.Header.Get("Authorization") != "Bearer at-1" {
				t.Errorf("openai auth = %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"hello"}}],"model":"m"}`))
		case "/v1/messages":
			if r.Header.Get("Authorization") != "Bearer at-2" || r.Header.Get("anthropic-version") != "2023-06-01" ||
				r.Header.Get("x-api-key") != "" {
				t.Errorf("anthropic headers = %v", r.Header)
			}
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"hi"}],"model":"m"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer gateway.Close()

	client := New()
	connection := models.AIConnection{
		Provider: models.AIFormatLiteLLMOIDC, Format: models.AIFormatLiteLLMOIDC, BaseURL: gateway.URL, Model: "m",
		Credentials: credentialsJSON(t, bundle, nil),
		OIDC:        &models.AIConnectionOIDC{Standard: models.AIStandardOpenAI, TokenURL: idp.URL},
	}
	request := Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}}
	if resp, err := client.Ask(context.Background(), connection, request); err != nil || resp.Message != "hello" {
		t.Fatalf("openai: %v %+v", err, resp)
	}
	connection.OIDC.Standard = models.AIStandardAnthropic
	if resp, err := client.Ask(context.Background(), connection, request); err != nil || resp.Message != "hi" {
		t.Fatalf("anthropic: %v %+v", err, resp)
	}
	// Same settings (Standard is not part of the token) → one token, then one
	// more after the 401.
	if tokens.Load() != 2 || calls.Load() != 3 {
		t.Errorf("tokens = %d, calls = %d", tokens.Load(), calls.Load())
	}
}

func TestOIDCTokenError(t *testing.T) {
	_, bundle := testP12(t, "secret")
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"bad assertion"}`))
	}))
	defer idp.Close()
	connection := models.AIConnection{
		Format: models.AIFormatLiteLLMOIDC, BaseURL: "https://llm.example.com", Model: "m",
		Credentials: credentialsJSON(t, bundle, nil), OIDC: &models.AIConnectionOIDC{TokenURL: idp.URL},
	}
	_, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf("user", "x")}})
	var refused ErrRefused
	if !errors.As(err, &refused) || refused.Status != 400 || !strings.Contains(refused.Detail, "invalid_client: bad assertion") {
		t.Errorf("err = %v", err)
	}
}

// Without a token URL there is no token request: the signed JWT (aud = the
// base URL, scope claim when scopes are set) is the Bearer itself, cached, and
// re-signed once on a 401.
func TestAskOIDCDirectJWT(t *testing.T) {
	key, bundle := testP12(t, "secret")
	var calls atomic.Int32
	var bearers []string
	var gatewayURL string
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		bearers = append(bearers, bearer)
		claims := oidcClaims{}
		parsed, err := jwt.ParseWithClaims(bearer, &claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
			jwt.WithValidMethods([]string{"RS256"}), jwt.WithAudience(gatewayURL))
		if err != nil || !parsed.Valid {
			t.Errorf("bearer is not the signed JWT: %v", err)
		} else if parsed.Header["kid"] != "kid-1" || claims.Issuer != "client-1" || claims.Subject != "client-1" ||
			claims.Scope != "llm.read llm.write" || len(claims.ID) != 32 ||
			!claims.ExpiresAt.Time.Equal(claims.IssuedAt.Add(5*time.Minute)) {
			t.Errorf("claims = %+v header = %v", claims, parsed.Header)
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("X-Tenant") != "acme" {
			t.Errorf("path %s headers %v", r.URL.Path, r.Header)
		}
		if n == 2 { // refuse once: the JWT is re-signed and the call retried
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer gateway.Close()
	gatewayURL = gateway.URL

	connection := models.AIConnection{
		Provider: models.AIFormatLiteLLMOIDC, Format: models.AIFormatLiteLLMOIDC, BaseURL: gateway.URL, Model: "m",
		Credentials: credentialsJSON(t, bundle, nil),
		OIDC:        &models.AIConnectionOIDC{Standard: models.AIStandardOpenAI, Scopes: "llm.read, llm.write"},
		Headers:     []models.AIHeader{{Name: "X-Tenant", Value: "acme"}},
	}
	if !connection.Configured() {
		t.Fatal("a connection without a token URL is not configured")
	}
	client := New()
	request := Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}}
	for i := 0; i < 2; i++ {
		if resp, err := client.Ask(context.Background(), connection, request); err != nil || resp.Message != "ok" {
			t.Fatalf("ask %d: %v %+v", i, err, resp)
		}
	}
	// call 1 ok; call 2 refused with the cached JWT; call 3 re-signed.
	if calls.Load() != 3 || bearers[0] != bearers[1] || bearers[1] == bearers[2] {
		t.Errorf("calls = %d, cached/re-signed bearers wrong", calls.Load())
	}
}

func TestResolveOIDCWithoutTokenURL(t *testing.T) {
	_, bundle := testP12(t, "secret")
	creds := credentialsJSON(t, bundle, nil)
	if _, err := ValidateOIDC(OIDCSettings{Audience: "https://gateway.example.com", Credentials: creds}); err != nil {
		t.Errorf("empty token URL refused: %v", err)
	}
	if _, err := ValidateOIDC(OIDCSettings{Audience: "nope", Credentials: creds}); err == nil {
		t.Error("an empty token URL with no usable base URL accepted")
	}
	if _, err := ValidateOIDC(OIDCSettings{TokenURL: "nope", Audience: "https://gateway.example.com", Credentials: creds}); err == nil {
		t.Error("an invalid token URL accepted")
	}
}
