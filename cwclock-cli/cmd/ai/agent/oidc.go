package agent

// litellm-oidc-pkjwt: an AI gateway (typically LiteLLM, which speaks both the
// OpenAI and the Anthropic APIs) behind an OIDC authorization server. The
// gateway takes a Bearer access token obtained with the client credentials
// grant, the client authenticating with a JWT assertion (RS256) signed by its
// own private key (private_key_jwt, RFC 7523). The key comes from ONE value,
// litellm_oidc_pkjwt_credentials_b64, auto-detected: a credentials JSON (raw or
// base64), a PKCS#12 bundle in base64, or a PEM private key.
//
// The token URL is optional (global/ai-instruct-2): left empty, there is no
// token request and the same signed JWT (aud = litellm_oidc_pkjwt_base_url,
// scope claim when scopes are set) is sent directly as the Bearer, re-signed a
// minute before it expires and once on a 401.

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"cwclock/utils"

	"software.sslmate.com/src/go-pkcs12"
)

const (
	providerLiteLLMOIDC = "litellm-oidc-pkjwt"

	oidcStandardOpenAI    = "openai"
	oidcStandardAnthropic = "anthropic"

	oidcCredentialsJSON = "json"
	oidcCredentialsP12  = "p12"
	oidcCredentialsPEM  = "pem"

	oidcAssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	oidcAssertionTTL  = 5 * time.Minute
	oidcExpiryDelta   = time.Minute
)

// oidcSettings is the provider configuration (litellm_oidc_pkjwt_* keys).
type oidcSettings struct {
	// TokenURL is optional: empty sends the signed JWT directly as Bearer, with
	// Audience (the configured base URL) as its aud.
	TokenURL    string
	Audience    string
	Credentials string
	ClientID    string
	KeyID       string
	Password    string
	Scopes      string
}

type oidcCredentialsDoc struct {
	ClientID string `json:"client_id"`
	KID      string `json:"kid"`
	PKCS12   string `json:"pkcs12"`
	Password string `json:"password"`
	Scope    string `json:"scope"`
}

// oidcAuth signs assertions, fetches access tokens and caches them.
type oidcAuth struct {
	key      *rsa.PrivateKey
	clientID string
	keyID    string
	tokenURL string
	audience string
	scopes   []string

	mu     sync.Mutex
	token  string
	expiry time.Time
}

func parseOIDCScopes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' })
}

func oidcCredentialsError(reason string) error {
	return errors.New("litellm-oidc-pkjwt credentials: " + reason)
}

// detectOIDCCredentials returns the kind and, for json, the document; for p12
// and pem the decoded bytes.
func detectOIDCCredentials(raw string) (string, *oidcCredentialsDoc, []byte, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil, nil, oidcCredentialsError("litellm_oidc_pkjwt_credentials_b64 is not set: expected a " +
			"credentials JSON or a PKCS#12 (.p12) bundle, base64-encoded")
	}
	if doc, ok := parseOIDCCredentialsJSON([]byte(value)); ok {
		return oidcCredentialsJSON, doc, nil, nil
	}
	if strings.Contains(value, "-----BEGIN ") {
		return oidcCredentialsPEM, nil, []byte(value), nil
	}
	if decoded, err := decodeBase64Lenient(value); err == nil && len(decoded) > 0 {
		if doc, ok := parseOIDCCredentialsJSON(bytes.TrimSpace(decoded)); ok {
			return oidcCredentialsJSON, doc, nil, nil
		}
		if bytes.Contains(decoded, []byte("-----BEGIN ")) {
			return oidcCredentialsPEM, nil, decoded, nil
		}
		if decoded[0] == 0x30 {
			return oidcCredentialsP12, nil, decoded, nil
		}
		if inner, err := decodeBase64Lenient(string(decoded)); err == nil && len(inner) > 0 && inner[0] == 0x30 {
			return oidcCredentialsP12, nil, inner, nil
		}
	}
	return "", nil, nil, oidcCredentialsError("unrecognized: expected a credentials JSON (client_id, kid, pkcs12, " +
		"password, scope) or a PKCS#12 (.p12) bundle, base64-encoded, or a PEM private key")
}

func parseOIDCCredentialsJSON(data []byte) (*oidcCredentialsDoc, bool) {
	if len(data) == 0 || data[0] != '{' {
		return nil, false
	}
	var doc oidcCredentialsDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, false
	}
	return &doc, true
}

// newOIDCAuth decodes the credentials and merges them with the settings: the
// separate settings win for client ID, key ID and password (scopes override the
// JSON scope); the JSON fills the blanks. Any other JSON field (uid...) is
// ignored, never taken for the client ID.
func newOIDCAuth(s oidcSettings) (*oidcAuth, error) {
	kind, doc, decoded, err := detectOIDCCredentials(s.Credentials)
	if err != nil {
		return nil, err
	}
	clientID, keyID, password := strings.TrimSpace(s.ClientID), strings.TrimSpace(s.KeyID), s.Password
	scopes := parseOIDCScopes(s.Scopes)

	var key *rsa.PrivateKey
	switch kind {
	case oidcCredentialsJSON:
		if clientID == "" {
			clientID = strings.TrimSpace(doc.ClientID)
		}
		if keyID == "" {
			keyID = strings.TrimSpace(doc.KID)
		}
		if password == "" {
			password = doc.Password
		}
		if len(scopes) == 0 {
			scopes = parseOIDCScopes(doc.Scope)
		}
		if strings.TrimSpace(doc.PKCS12) == "" {
			return nil, oidcCredentialsError("the credentials JSON has no \"pkcs12\" field")
		}
		der, err := decodeBase64Lenient(doc.PKCS12)
		if err != nil {
			return nil, oidcCredentialsError("the \"pkcs12\" field is not base64")
		}
		if len(der) > 0 && der[0] != 0x30 {
			if inner, err := decodeBase64Lenient(string(der)); err == nil && len(inner) > 0 && inner[0] == 0x30 {
				der = inner
			}
		}
		if key, err = decodeOIDCP12(der, password); err != nil {
			return nil, err
		}
	case oidcCredentialsP12:
		if key, err = decodeOIDCP12(decoded, password); err != nil {
			return nil, err
		}
	case oidcCredentialsPEM:
		if key, err = parseOIDCPEMKey(decoded); err != nil {
			return nil, err
		}
	}

	var missing []string
	if clientID == "" {
		missing = append(missing, "client ID (litellm_oidc_pkjwt_client_id)")
	}
	if keyID == "" {
		missing = append(missing, "key ID (litellm_oidc_pkjwt_key_id)")
	}
	if len(missing) > 0 {
		return nil, oidcCredentialsError("missing " + strings.Join(missing, " and ") +
			", or client_id / kid in the credentials JSON")
	}
	tokenURL := strings.TrimSpace(s.TokenURL)
	if tokenURL != "" && !isHTTPURL(tokenURL) {
		return nil, oidcCredentialsError("litellm_oidc_pkjwt_token_url must be an http or https URL")
	}
	audience := strings.TrimRight(strings.TrimSpace(s.Audience), "/")
	if tokenURL == "" && !isHTTPURL(audience) {
		return nil, oidcCredentialsError("without litellm_oidc_pkjwt_token_url, litellm_oidc_pkjwt_base_url (the JWT audience) must be an http or https URL")
	}
	return &oidcAuth{key: key, clientID: clientID, keyID: keyID, tokenURL: tokenURL, audience: audience, scopes: scopes}, nil
}

func isHTTPURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// direct reports whether the signed JWT is the Bearer itself (no token URL).
func (a *oidcAuth) direct() bool { return a.tokenURL == "" }

// decodeOIDCP12 opens the bundle trying the password as given, trimmed, then
// trimmed with a trailing newline.
func decodeOIDCP12(der []byte, password string) (*rsa.PrivateKey, error) {
	trimmed := strings.TrimSpace(password)
	candidates := []string{password}
	for _, p := range []string{trimmed, trimmed + "\n"} {
		if p != password {
			candidates = append(candidates, p)
		}
	}
	var (
		key any
		err error
	)
	for _, p := range candidates {
		key, _, _, err = pkcs12.DecodeChain(der, p)
		if !errors.Is(err, pkcs12.ErrIncorrectPassword) {
			break
		}
	}
	if errors.Is(err, pkcs12.ErrIncorrectPassword) {
		return nil, oidcCredentialsError("wrong P12 password (litellm_oidc_pkjwt_p12_password)")
	}
	if err != nil {
		return nil, oidcCredentialsError("the PKCS#12 bundle cannot be decoded: " + err.Error())
	}
	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, oidcCredentialsError(fmt.Sprintf("the PKCS#12 private key is %T, RSA required", key))
	}
	return rsaKey, nil
}

func parseOIDCPEMKey(data []byte) (*rsa.PrivateKey, error) {
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return nil, oidcCredentialsError("no PRIVATE KEY or RSA PRIVATE KEY PEM block found")
		}
		switch block.Type {
		case "RSA PRIVATE KEY":
			key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
			if err != nil {
				return nil, oidcCredentialsError("invalid PKCS#1 private key")
			}
			return key, nil
		case "PRIVATE KEY":
			parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
			if err != nil {
				return nil, oidcCredentialsError("invalid PKCS#8 private key")
			}
			key, ok := parsed.(*rsa.PrivateKey)
			if !ok {
				return nil, oidcCredentialsError(fmt.Sprintf("the private key is %T, RSA required", parsed))
			}
			return key, nil
		}
	}
}

// decodeBase64Lenient tolerates whitespace, line breaks and missing padding.
func decodeBase64Lenient(s string) ([]byte, error) {
	s = strings.Join(strings.Fields(s), "")
	if out, err := base64.StdEncoding.DecodeString(s); err == nil {
		return out, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}

// assertion is the signed client assertion: RS256, kid header, iss = sub =
// client ID, aud = token URL (the base URL when sent directly as Bearer, with
// a scope claim when scopes are set), iat = nbf = now, exp = now + 5 min,
// random jti.
func (a *oidcAuth) assertion(now time.Time) (string, error) {
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", err
	}
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": a.keyID})
	payload := map[string]any{
		"iss": a.clientID, "sub": a.clientID, "aud": a.tokenURL,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(oidcAssertionTTL).Unix(),
		"jti": hex.EncodeToString(jti),
	}
	if a.direct() {
		payload["aud"] = a.audience
		if len(a.scopes) > 0 {
			payload["scope"] = strings.Join(a.scopes, " ")
		}
	}
	claims, _ := json.Marshal(payload)
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + enc.EncodeToString(signature), nil
}

// accessToken returns the cached token, or a new one when there is none or it
// expires within a minute: from the token endpoint, or the signed JWT itself
// without a token URL.
func (a *oidcAuth) accessToken(ctx context.Context, client *http.Client) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if a.token != "" && a.expiry.Sub(now) > oidcExpiryDelta {
		return a.token, nil
	}
	assertion, err := a.assertion(now)
	if err != nil {
		return "", err
	}
	if a.direct() {
		// No token URL: the signed JWT is the Bearer itself.
		a.token, a.expiry = assertion, now.Add(oidcAssertionTTL)
		return a.token, nil
	}
	form := url.Values{
		"grant_type":            {"client_credentials"},
		"client_assertion_type": {oidcAssertionType},
		"client_assertion":      {assertion},
	}
	if len(a.scopes) > 0 {
		form.Set("scope", strings.Join(a.scopes, " "))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	formBody := []byte(form.Encode())
	tokenFailure := func(status int, answer string, cause error, message string) *ProviderError {
		secrets := collectSecrets(req.Header, assertion)
		return &ProviderError{
			Message:      maskBody(message, secrets),
			HTTPCode:     status,
			Endpoint:     maskText(maskURL(a.tokenURL), secrets),
			Step:         StepToken,
			Body:         maskBody(answer, secrets),
			TokenRequest: maskRequest(req.Method, req.URL.String(), req.Header, formBody, true, nil, secrets),
			cause:        cause,
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", tokenFailure(0, err.Error(), err, "OIDC token request failed: "+err.Error())
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", tokenFailure(resp.StatusCode, err.Error(), err, "OIDC token response could not be read: "+err.Error())
	}
	var body struct {
		AccessToken      string          `json:"access_token"`
		ExpiresIn        json.RawMessage `json:"expires_in"`
		Error            string          `json:"error"`
		ErrorDescription string          `json:"error_description"`
	}
	_ = json.Unmarshal(raw, &body)
	if resp.StatusCode >= 300 || body.AccessToken == "" {
		detail := strings.TrimSpace(string(raw))
		if body.Error != "" {
			detail = strings.TrimSpace(body.Error + ": " + body.ErrorDescription)
		}
		return "", tokenFailure(resp.StatusCode, string(raw), nil,
			fmt.Sprintf("OIDC token endpoint error (http %d): %s", resp.StatusCode, detail))
	}
	expiresIn, _ := strconv.ParseInt(strings.Trim(string(body.ExpiresIn), `"`), 10, 64)
	if expiresIn <= 0 {
		expiresIn = 300
	}
	a.token, a.expiry = body.AccessToken, now.Add(time.Duration(expiresIn)*time.Second)
	return a.token, nil
}

func (a *oidcAuth) invalidate() {
	a.mu.Lock()
	a.token = ""
	a.mu.Unlock()
}

// oidcBaseURL is the gateway root with /v1 appended once, so /chat/completions
// and /messages land on /v1/... whether or not the configured URL ends with it.
func oidcBaseURL(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(base, "/v1") {
		return base
	}
	return base + "/v1"
}

// oidcEndpoint is the full URL a standard is asked at.
func oidcEndpoint(base, standard string) string {
	if standard == oidcStandardAnthropic {
		return oidcBaseURL(base) + "/messages"
	}
	return oidcBaseURL(base) + "/chat/completions"
}

// postProvider sends a JSON body to the provider with its authentication:
// apiKeyHeader(req) for a key-based provider, a Bearer access token for
// litellm-oidc-pkjwt — a 401 then drops the token and retries once.
//
// It also returns the request sent last (the retried one after a 401), for the
// troubleshooting details; a network error is a *ProviderError.
func (agent *LLMAgent) postProvider(ctx context.Context, endpoint string, body []byte,
	headers map[string]string, apiKeyHeader func(*http.Request)) (*http.Response, *http.Request, error) {
	if agent.extraHeadersErr != nil {
		return nil, nil, agent.extraHeadersErr
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create request: %w", err)
		}
		setAdditionalHeaders(req, agent.extraHeaders) // first: the CLI's own headers win
		req.Header.Set("Content-Type", "application/json")
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		if agent.oidc != nil {
			token, err := agent.oidc.accessToken(ctx, agent.httpClient)
			if err != nil {
				return nil, nil, err
			}
			req.Header.Set("Authorization", "Bearer "+token)
		} else {
			apiKeyHeader(req)
		}
		resp, err := agent.httpClient.Do(req)
		if err != nil {
			return nil, req, agent.modelFailure(req, body, 0, nil, err, utils.EMPTY)
		}
		if agent.oidc != nil && attempt == 0 && resp.StatusCode == http.StatusUnauthorized {
			resp.Body.Close()
			agent.oidc.invalidate()
			continue
		}
		return resp, req, nil
	}
}
