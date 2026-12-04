package agent

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"crypto"

	"software.sslmate.com/src/go-pkcs12"
)

func testOIDCBundle(t *testing.T, password string) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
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

func testOIDCJSON(bundle []byte, extra map[string]string) string {
	doc := map[string]string{"client_id": "client-1", "kid": "kid-1", "password": "secret\n",
		"pkcs12": base64.StdEncoding.EncodeToString(bundle), "uid": "not-the-client-id"}
	for k, v := range extra {
		doc[k] = v
	}
	raw, _ := json.Marshal(doc)
	return string(raw)
}

func TestDetectOIDCCredentials(t *testing.T) {
	key, bundle := testOIDCBundle(t, "secret")
	doc := testOIDCJSON(bundle, nil)
	p12 := base64.StdEncoding.EncodeToString(bundle)
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}))
	cases := map[string]string{
		doc: oidcCredentialsJSON,
		base64.StdEncoding.EncodeToString([]byte(doc)): oidcCredentialsJSON,
		p12: oidcCredentialsP12,
		base64.StdEncoding.EncodeToString([]byte(p12)): oidcCredentialsP12,
		pemKey: oidcCredentialsPEM,
	}
	for in, want := range cases {
		if got, _, _, err := detectOIDCCredentials(in); err != nil || got != want {
			t.Errorf("detect(%.30q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "nope!", base64.StdEncoding.EncodeToString([]byte("hello"))} {
		if _, _, _, err := detectOIDCCredentials(bad); err == nil {
			t.Errorf("detect(%q) accepted", bad)
		}
	}
}

func TestNewOIDCAuthAndAssertion(t *testing.T) {
	key, bundle := testOIDCBundle(t, "secret")
	creds := base64.StdEncoding.EncodeToString([]byte(testOIDCJSON(bundle, map[string]string{"scope": "a,b"})))
	auth, err := newOIDCAuth(oidcSettings{TokenURL: "https://idp.example.com/token", Credentials: creds})
	if err != nil {
		t.Fatal(err)
	}
	if auth.clientID != "client-1" || auth.keyID != "kid-1" || strings.Join(auth.scopes, " ") != "a b" {
		t.Errorf("auth = %+v", auth)
	}
	now := time.Unix(1700000000, 0)
	signed, err := auth.assertion(now)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(signed, ".")
	if len(parts) != 3 {
		t.Fatalf("assertion = %q", signed)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("signature: %v", err)
	}
	var header map[string]string
	var claims map[string]any
	raw, _ := base64.RawURLEncoding.DecodeString(parts[0])
	_ = json.Unmarshal(raw, &header)
	raw, _ = base64.RawURLEncoding.DecodeString(parts[1])
	_ = json.Unmarshal(raw, &claims)
	if header["alg"] != "RS256" || header["kid"] != "kid-1" {
		t.Errorf("header = %v", header)
	}
	if claims["iss"] != "client-1" || claims["sub"] != "client-1" || claims["aud"] != "https://idp.example.com/token" ||
		claims["iat"].(float64) != 1700000000 || claims["nbf"].(float64) != 1700000000 ||
		claims["exp"].(float64) != 1700000300 || len(claims["jti"].(string)) != 32 {
		t.Errorf("claims = %v", claims)
	}

	// No client ID anywhere: uid is never used.
	if _, err := newOIDCAuth(oidcSettings{TokenURL: "https://idp.example.com/token",
		Credentials: testOIDCJSON(bundle, map[string]string{"client_id": ""})}); err == nil {
		t.Error("missing client id accepted")
	}
	// Bare P12 with IDs and password from the settings; wrong password refused.
	p12 := base64.StdEncoding.EncodeToString(bundle)
	if _, err := newOIDCAuth(oidcSettings{TokenURL: "https://x/t", Credentials: p12, ClientID: "c", KeyID: "k", Password: "secret"}); err != nil {
		t.Errorf("p12: %v", err)
	}
	if _, err := newOIDCAuth(oidcSettings{TokenURL: "https://x/t", Credentials: p12, ClientID: "c", KeyID: "k", Password: "bad"}); err == nil {
		t.Error("wrong password accepted")
	}
}

func TestOIDCEndpoint(t *testing.T) {
	cases := [][3]string{
		{"https://llm.example.com", oidcStandardOpenAI, "https://llm.example.com/v1/chat/completions"},
		{"https://llm.example.com/v1/", oidcStandardOpenAI, "https://llm.example.com/v1/chat/completions"},
		{"https://llm.example.com/", oidcStandardAnthropic, "https://llm.example.com/v1/messages"},
		{"https://llm.example.com/v1", oidcStandardAnthropic, "https://llm.example.com/v1/messages"},
	}
	for _, c := range cases {
		if got := oidcEndpoint(c[0], c[1]); got != c[2] {
			t.Errorf("oidcEndpoint(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestPostProviderOIDCRetriesOn401(t *testing.T) {
	_, bundle := testOIDCBundle(t, "secret")
	tokens := 0
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_assertion_type") != oidcAssertionType || r.Form.Has("scope") {
			t.Errorf("form = %v", r.Form)
		}
		tokens++
		_, _ = w.Write([]byte(`{"access_token":"at-` + string(rune('0'+tokens)) + `","expires_in":3600}`))
	}))
	defer idp.Close()
	calls := 0
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer at-2" || r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Errorf("headers = %v", r.Header)
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"hi"}]}`))
	}))
	defer gw.Close()
	auth, err := newOIDCAuth(oidcSettings{TokenURL: idp.URL, Credentials: testOIDCJSON(bundle, nil)})
	if err != nil {
		t.Fatal(err)
	}
	agent := &LLMAgent{provider: providerLiteLLMOIDC, standard: oidcStandardAnthropic, oidc: auth,
		httpClient: &http.Client{}, providerBaseUrl: oidcBaseURL(gw.URL), modelName: "m"}
	resp, err := agent.callClaude(context.Background(), ClaudeRequest{Model: "m", MaxTokens: 10})
	if err != nil || len(resp.Content) != 1 {
		t.Fatalf("callClaude: %v %+v", err, resp)
	}
	if tokens != 2 || calls != 2 {
		t.Errorf("tokens = %d, calls = %d", tokens, calls)
	}
}
