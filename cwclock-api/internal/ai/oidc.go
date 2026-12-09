package ai

// litellm-oidc-pkjwt: an AI gateway (typically LiteLLM, which speaks both the
// OpenAI and the Anthropic APIs) behind an OIDC authorization server. The
// gateway takes a Bearer access token obtained with the client credentials
// grant, the client authenticating with a JWT assertion signed by its own
// private key (private_key_jwt, RFC 7523). The token URL is optional
// (global/ai-instruct-2): left empty, there is no token request and the same
// signed JWT (aud = the subscription's base URL) is the Bearer itself, for
// gateways that verify it directly. The key comes from ONE credentials
// value, auto-detected: a credentials JSON, a PKCS#12 bundle in base64, or a PEM
// private key.

import (
	"bytes"
	"context"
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
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"software.sslmate.com/src/go-pkcs12"

	"cwclock-api/internal/models"
)

// The kinds of credentials the detection recognizes.
const (
	OIDCCredentialsJSON = "json"
	OIDCCredentialsP12  = "p12"
	OIDCCredentialsPEM  = "pem"
)

const (
	oidcAssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	oidcAssertionTTL  = 5 * time.Minute
	// oidcExpiryDelta is how long before its expiry a cached token is renewed.
	oidcExpiryDelta = time.Minute
)

// ErrOIDCCredentials is credentials that are none of the accepted shapes, or lack
// what the assertion needs. The message names what was expected.
type ErrOIDCCredentials struct{ Reason string }

func (e ErrOIDCCredentials) Error() string { return "ai: OIDC credentials: " + e.Reason }

// OIDCSettings is what a token request needs, as a connection stores it.
// TokenURL may be empty: the signed JWT is then sent directly as Bearer, with
// Audience (the subscription's base URL) as its aud.
type OIDCSettings struct {
	TokenURL    string
	Audience    string
	Credentials string
	ClientID    string
	KeyID       string
	Password    string
	Scopes      string
}

// OIDCSettingsOf reads them off a connection.
func OIDCSettingsOf(connection models.AIConnection) OIDCSettings {
	s := OIDCSettings{Credentials: connection.Credentials, Password: connection.P12Password,
		Audience: strings.TrimRight(strings.TrimSpace(connection.BaseURL), "/")}
	if connection.OIDC != nil {
		s.TokenURL, s.ClientID, s.KeyID, s.Scopes =
			connection.OIDC.TokenURL, connection.OIDC.ClientID, connection.OIDC.KeyID, connection.OIDC.Scopes
	}
	return s
}

// oidcCredentialsJSON is the credentials document. Any other field (uid...) is
// ignored, and never taken for the client ID.
type oidcCredentialsJSON struct {
	ClientID string `json:"client_id"`
	KID      string `json:"kid"`
	PKCS12   string `json:"pkcs12"`
	Password string `json:"password"`
	Scope    string `json:"scope"`
}

// oidcSigner is the resolved client: the key, who it signs as, and for what.
type oidcSigner struct {
	key      *rsa.PrivateKey
	clientID string
	keyID    string
	tokenURL string
	// audience is the aud of a directly sent JWT (no token URL).
	audience string
	scopes   []string
}

// direct reports whether the signed JWT is the Bearer itself (no token URL).
func (s *oidcSigner) direct() bool { return s.tokenURL == "" }

// ParseOIDCScopes splits a scope list on spaces and commas.
func ParseOIDCScopes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' })
}

// DetectOIDCCredentials says what a credentials value is, without decrypting
// anything: json, p12 or pem, or an ErrOIDCCredentials.
func DetectOIDCCredentials(raw string) (string, error) {
	kind, _, _, err := detectOIDCCredentials(raw)
	return kind, err
}

// detectOIDCCredentials returns the kind and, for json, the parsed document; for
// p12 and pem the decoded bytes.
func detectOIDCCredentials(raw string) (string, *oidcCredentialsJSON, []byte, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil, nil, ErrOIDCCredentials{Reason: "empty: expected a credentials JSON, a PKCS#12 (.p12) bundle in base64 or a PEM private key"}
	}
	if doc, ok := parseCredentialsJSON([]byte(value)); ok {
		return OIDCCredentialsJSON, doc, nil, nil
	}
	if strings.Contains(value, "-----BEGIN ") {
		return OIDCCredentialsPEM, nil, []byte(value), nil
	}
	decoded, err := decodeBase64(value)
	if err == nil && len(decoded) > 0 {
		if doc, ok := parseCredentialsJSON(bytes.TrimSpace(decoded)); ok {
			return OIDCCredentialsJSON, doc, nil, nil
		}
		if bytes.Contains(decoded, []byte("-----BEGIN ")) {
			return OIDCCredentialsPEM, nil, decoded, nil
		}
		if decoded[0] == 0x30 {
			return OIDCCredentialsP12, nil, decoded, nil
		}
		if inner, err := decodeBase64(string(decoded)); err == nil && len(inner) > 0 && inner[0] == 0x30 {
			return OIDCCredentialsP12, nil, inner, nil
		}
	}
	return "", nil, nil, ErrOIDCCredentials{Reason: "unrecognized: expected a credentials JSON " +
		"(client_id, kid, pkcs12, password, scope), a PKCS#12 (.p12) bundle in base64 or a PEM private key"}
}

func parseCredentialsJSON(data []byte) (*oidcCredentialsJSON, bool) {
	if len(data) == 0 || data[0] != '{' {
		return nil, false
	}
	var doc oidcCredentialsJSON
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, false
	}
	return &doc, true
}

// resolveOIDC decodes the credentials and merges them with the settings: the
// separate settings win for client ID, key ID and password (scopes override the
// JSON scope); the JSON fills the blanks.
func resolveOIDC(s OIDCSettings) (*oidcSigner, string, error) {
	kind, doc, decoded, err := detectOIDCCredentials(s.Credentials)
	if err != nil {
		return nil, "", err
	}
	clientID, keyID, password := strings.TrimSpace(s.ClientID), strings.TrimSpace(s.KeyID), s.Password
	scopes := ParseOIDCScopes(s.Scopes)

	var key *rsa.PrivateKey
	switch kind {
	case OIDCCredentialsJSON:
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
			scopes = ParseOIDCScopes(doc.Scope)
		}
		if strings.TrimSpace(doc.PKCS12) == "" {
			return nil, kind, ErrOIDCCredentials{Reason: "the credentials JSON has no \"pkcs12\" field"}
		}
		der, err := decodeBase64(doc.PKCS12)
		if err != nil {
			return nil, kind, ErrOIDCCredentials{Reason: "the \"pkcs12\" field is not base64"}
		}
		if len(der) > 0 && der[0] != 0x30 {
			if inner, err := decodeBase64(string(der)); err == nil && len(inner) > 0 && inner[0] == 0x30 {
				der = inner
			}
		}
		if key, err = decodeP12(der, password); err != nil {
			return nil, kind, err
		}
	case OIDCCredentialsP12:
		if key, err = decodeP12(decoded, password); err != nil {
			return nil, kind, err
		}
	case OIDCCredentialsPEM:
		if key, err = parsePEMKey(decoded); err != nil {
			return nil, kind, err
		}
	}

	var missing []string
	if clientID == "" {
		missing = append(missing, "client ID")
	}
	if keyID == "" {
		missing = append(missing, "key ID")
	}
	if len(missing) > 0 {
		return nil, kind, ErrOIDCCredentials{Reason: "missing " + strings.Join(missing, " and ") +
			" (set it on the subscription, or as client_id / kid in the credentials JSON)"}
	}
	tokenURL := strings.TrimSpace(s.TokenURL)
	if tokenURL != "" && !isHTTPURL(tokenURL) {
		return nil, kind, ErrOIDCCredentials{Reason: "the token URL must be an http or https URL"}
	}
	audience := strings.TrimRight(strings.TrimSpace(s.Audience), "/")
	if tokenURL == "" && !isHTTPURL(audience) {
		return nil, kind, ErrOIDCCredentials{Reason: "without a token URL, the base URL (the JWT audience) must be an http or https URL"}
	}
	return &oidcSigner{key: key, clientID: clientID, keyID: keyID, tokenURL: tokenURL, audience: audience, scopes: scopes}, kind, nil
}

func isHTTPURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// ValidateOIDC checks a connection's settings end to end (credentials decoded,
// key usable, client and key IDs known) without calling anybody, and returns the
// detected credentials kind.
func ValidateOIDC(s OIDCSettings) (string, error) {
	_, kind, err := resolveOIDC(s)
	return kind, err
}

// decodeP12 opens the bundle trying the password as given, trimmed, then
// trimmed with a trailing newline (easily lost or added when copied around).
func decodeP12(der []byte, password string) (*rsa.PrivateKey, error) {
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
		return nil, ErrOIDCCredentials{Reason: "wrong P12 password"}
	}
	if err != nil {
		return nil, ErrOIDCCredentials{Reason: "the PKCS#12 bundle cannot be decoded: " + err.Error()}
	}
	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, ErrOIDCCredentials{Reason: fmt.Sprintf("the PKCS#12 private key is %T, RSA required", key)}
	}
	return rsaKey, nil
}

// parsePEMKey reads the first PRIVATE KEY (PKCS#8) or RSA PRIVATE KEY (PKCS#1) block.
func parsePEMKey(data []byte) (*rsa.PrivateKey, error) {
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return nil, ErrOIDCCredentials{Reason: "no PRIVATE KEY or RSA PRIVATE KEY PEM block found"}
		}
		switch block.Type {
		case "RSA PRIVATE KEY":
			key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
			if err != nil {
				return nil, ErrOIDCCredentials{Reason: "invalid PKCS#1 private key"}
			}
			return key, nil
		case "PRIVATE KEY":
			parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
			if err != nil {
				return nil, ErrOIDCCredentials{Reason: "invalid PKCS#8 private key"}
			}
			key, ok := parsed.(*rsa.PrivateKey)
			if !ok {
				return nil, ErrOIDCCredentials{Reason: fmt.Sprintf("the private key is %T, RSA required", parsed)}
			}
			return key, nil
		}
	}
}

// decodeBase64 tolerates whitespace, line breaks and missing padding.
func decodeBase64(s string) ([]byte, error) {
	s = strings.Join(strings.Fields(s), "")
	if out, err := base64.StdEncoding.DecodeString(s); err == nil {
		return out, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}

// oidcClaims are the assertion's claims; Scope is only set on a directly sent
// JWT (the token request carries the scopes in its form instead).
type oidcClaims struct {
	jwt.RegisteredClaims
	Scope string `json:"scope,omitempty"`
}

// assertion is the client's signed proof of identity: RS256, kid header,
// iss = sub = client ID, aud = token URL (or the base URL when the JWT is the
// Bearer itself, with a scope claim when scopes are set), five minutes of
// validity.
func (s *oidcSigner) assertion(now time.Time) (string, error) {
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", err
	}
	claims := oidcClaims{RegisteredClaims: jwt.RegisteredClaims{
		Issuer:    s.clientID,
		Subject:   s.clientID,
		Audience:  jwt.ClaimStrings{s.tokenURL},
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(oidcAssertionTTL)),
		ID:        hex.EncodeToString(jti),
	}}
	if s.direct() {
		claims.Audience = jwt.ClaimStrings{s.audience}
		if len(s.scopes) > 0 {
			claims.Scope = strings.Join(s.scopes, " ")
		}
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = s.keyID
	return token.SignedString(s.key)
}

// requestToken runs the client credentials grant.
func (s *oidcSigner) requestToken(ctx context.Context, client *http.Client, now time.Time) (string, time.Time, error) {
	assertion, err := s.assertion(now)
	if err != nil {
		return "", time.Time{}, err
	}
	form := url.Values{
		"grant_type":            {"client_credentials"},
		"client_assertion_type": {oidcAssertionType},
		"client_assertion":      {assertion},
	}
	if len(s.scopes) > 0 {
		form.Set("scope", strings.Join(s.scopes, " "))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", time.Time{}, err
	}

	var body struct {
		AccessToken      string          `json:"access_token"`
		ExpiresIn        json.RawMessage `json:"expires_in"`
		Error            string          `json:"error"`
		ErrorDescription string          `json:"error_description"`
	}
	_ = json.Unmarshal(raw, &body)
	if resp.StatusCode >= 300 || body.AccessToken == "" {
		detail := strings.TrimSpace(strings.TrimSpace(body.Error + ": " + body.ErrorDescription))
		if body.Error == "" {
			detail = snippet(raw)
		}
		status := resp.StatusCode
		if status < 300 {
			status = http.StatusBadGateway
		}
		return "", time.Time{}, ErrRefused{Status: status, Detail: "OIDC token endpoint: " + detail}
	}
	expiresIn := number(jsonValue(body.ExpiresIn))
	if expiresIn <= 0 {
		expiresIn = 300
	}
	return body.AccessToken, now.Add(time.Duration(expiresIn) * time.Second), nil
}

func jsonValue(raw json.RawMessage) any {
	var v any
	_ = json.Unmarshal(raw, &v)
	return v
}

// oidcTokens caches one token per distinct set of settings (so an edited
// subscription gets a fresh one), shared by every request through it.
type oidcTokens struct {
	mu      sync.Mutex
	entries map[string]*oidcEntry
}

type oidcEntry struct {
	mu     sync.Mutex
	signer *oidcSigner
	token  string
	expiry time.Time
}

func oidcCacheKey(s OIDCSettings) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		s.TokenURL, s.Audience, s.Credentials, s.ClientID, s.KeyID, s.Password, s.Scopes,
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (t *oidcTokens) entry(s OIDCSettings) (*oidcEntry, error) {
	key := oidcCacheKey(s)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entries == nil {
		t.entries = map[string]*oidcEntry{}
	}
	if e, ok := t.entries[key]; ok {
		return e, nil
	}
	signer, _, err := resolveOIDC(s)
	if err != nil {
		return nil, err
	}
	e := &oidcEntry{signer: signer}
	t.entries[key] = e
	return e, nil
}

// get returns the cached token, or a new one when it expires within a minute:
// from the token endpoint, or the signed JWT itself without a token URL.
func (e *oidcEntry) get(ctx context.Context, client *http.Client) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if e.token != "" && e.expiry.Sub(now) > oidcExpiryDelta {
		return e.token, nil
	}
	if e.signer.direct() {
		// No token URL: the signed JWT is the Bearer, re-signed when it
		// expires within a minute.
		token, err := e.signer.assertion(now)
		if err != nil {
			return "", err
		}
		e.token, e.expiry = token, now.Add(oidcAssertionTTL)
		return token, nil
	}
	token, expiry, err := e.signer.requestToken(ctx, client, now)
	if err != nil {
		return "", err
	}
	e.token, e.expiry = token, expiry
	return token, nil
}

func (e *oidcEntry) invalidate() {
	e.mu.Lock()
	e.token = ""
	e.mu.Unlock()
}

// oidcBaseURL is the gateway root with /v1 appended once, so the OpenAI and
// Anthropic paths (/chat/completions, /messages) land on /v1/... either way.
func oidcBaseURL(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(base, "/v1") {
		return base
	}
	return base + "/v1"
}

// OIDCEndpoint is the full URL a standard is asked at.
func OIDCEndpoint(base, standard string) string {
	if standard == models.AIStandardAnthropic {
		return oidcBaseURL(base) + "/messages"
	}
	return oidcBaseURL(base) + "/chat/completions"
}

// askOIDC gets (or reuses) an access token, then asks in the connection's
// standard with a Bearer header. A 401 drops the token and retries once.
func (c *Client) askOIDC(ctx context.Context, connection models.AIConnection,
	model string, request Request) (Response, error) {
	entry, err := c.oidc.entry(OIDCSettingsOf(connection))
	if err != nil {
		return Response{}, err
	}
	gateway := connection
	gateway.BaseURL = oidcBaseURL(connection.BaseURL)
	standard := models.AIStandardOpenAI
	if connection.OIDC != nil && connection.OIDC.Standard == models.AIStandardAnthropic {
		standard = models.AIStandardAnthropic
	}

	for attempt := 0; ; attempt++ {
		token, err := entry.get(ctx, c.httpFor(ctx))
		if err != nil {
			return Response{}, err
		}
		headers := map[string]string{"Authorization": "Bearer " + token}
		var response Response
		if standard == models.AIStandardAnthropic {
			headers["anthropic-version"] = "2023-06-01"
			response, err = c.askAnthropic(ctx, gateway, model, request, headers)
		} else {
			response, err = c.askOpenAI(ctx, gateway, model, request, headers)
		}
		var refused ErrRefused
		if attempt == 0 && errors.As(err, &refused) && refused.Status == http.StatusUnauthorized {
			entry.invalidate()
			continue
		}
		return response, err
	}
}
