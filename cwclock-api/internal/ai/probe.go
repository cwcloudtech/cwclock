package ai

// "Test the connection" (global/ai-instruct-3): one minimal request to the
// model through the very path a prompt takes (Ask: same URL building, auth,
// OIDC token or direct JWT, extra headers), recorded on the wire so the
// screen can show what failed (step, HTTP code, body) and the request to
// replay it with curl or Postman.
//
// Masking rule of the replayable request: the static secrets are write-only,
// so the API key and the extra headers' values are placeholders (<API key>,
// <value of NAME>) the user fills in; the Bearer of a litellm-oidc-pkjwt
// connection is short-lived and shown in clear with its expiry, and so is the
// signed assertion of its token request. The request objects go back to the
// caller only, never into a log line or a notification.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"cwclock-api/internal/models"
)

// The steps a test can fail at.
const (
	ProbeStepToken = "token"
	ProbeStepModel = "model"
)

// probeTimeout bounds a test: a connection that can't answer one word in this
// long is not one a user should save as working.
const probeTimeout = 30 * time.Second

// probeMaxTokens is the answer budget of a test: one word is enough.
const probeMaxTokens = 16

// probePrompt is the test's whole question.
const probePrompt = "Reply with the single word: OK"

// probeBodyLimit is how much of a provider's answer comes back to the screen.
const probeBodyLimit = 64 << 10

// ProbeRequest is a request as sent, masked by the rule above.
type ProbeRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	// BearerExpiresAt is when the Bearer in clear stops working (RFC 3339),
	// litellm-oidc-pkjwt only.
	BearerExpiresAt string `json:"bearer_expires_at,omitempty"`
}

// ProbeResult is what a test answers. HTTPCode is nil on a network error or a
// timeout (Body is then the error message).
type ProbeResult struct {
	OK         bool   `json:"ok"`
	HTTPCode   *int   `json:"http_code"`
	DurationMS int64  `json:"duration_ms"`
	Model      string `json:"model,omitempty"`
	Endpoint   string `json:"endpoint"`
	// Step is which call failed: token (the OIDC token endpoint) or model.
	Step string `json:"step,omitempty"`
	// Body is the provider's answer on a failure (secrets masked).
	Body string `json:"body,omitempty"`
	// Answer is the first characters of the model's answer on a success.
	Answer string `json:"answer,omitempty"`
	// Request is the last request sent to the model, TokenRequest the OIDC
	// token request, when one was made.
	Request      *ProbeRequest `json:"request,omitempty"`
	TokenRequest *ProbeRequest `json:"token_request,omitempty"`
	// Cid is the correlation id of the test call (set by the handler).
	Cid string `json:"cid,omitempty"`
}

// exchange is one request and its answer, as the recorder saw them.
type exchange struct {
	method   string
	url      string
	header   http.Header
	body     []byte
	status   int
	response []byte
	err      error
}

// token reports whether this is an OIDC token request (the only form-encoded
// request the client sends).
func (e *exchange) token() bool {
	return strings.HasPrefix(e.header.Get("Content-Type"), "application/x-www-form-urlencoded")
}

// recorder is a RoundTripper keeping every exchange of one test.
type recorder struct {
	base      http.RoundTripper
	exchanges []*exchange
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	ex := &exchange{method: req.Method, url: req.URL.String(), header: req.Header.Clone()}
	if req.Body != nil {
		raw, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		ex.body = raw
		req.Body = io.NopCloser(bytes.NewReader(raw))
	}
	r.exchanges = append(r.exchanges, ex)
	resp, err := r.base.RoundTrip(req)
	if err != nil {
		ex.err = err
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if err != nil {
		ex.err = err
		return nil, err
	}
	ex.status, ex.response = resp.StatusCode, raw
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	return resp, nil
}

// Probe tests connection with one minimal question, through Ask. Nothing is
// cached: a fresh OIDC token is requested, so the token step is tested too.
func (c *Client) Probe(ctx context.Context, connection models.AIConnection) ProbeResult {
	base := c.http.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	rec := &recorder{base: base}
	probe := &Client{http: &http.Client{Timeout: probeTimeout, Transport: rec}}

	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	started := time.Now()
	response, err := probe.Ask(ctx, connection, Request{
		Messages:  []Turn{TurnOf(models.AIChatRoleUser, probePrompt)},
		MaxTokens: probeMaxTokens,
	})
	result := ProbeResult{DurationMS: time.Since(started).Milliseconds(), Model: strings.TrimSpace(connection.Model)}

	var last *exchange
	if n := len(rec.exchanges); n > 0 {
		last = rec.exchanges[n-1]
	}
	for _, ex := range rec.exchanges {
		if ex.token() {
			result.TokenRequest = tokenProbeRequest(ex)
		} else {
			result.Request = modelProbeRequest(ex, connection)
		}
	}
	if result.Request != nil && connection.IsOIDC() {
		if expiry := probe.oidc.expiry(); !expiry.IsZero() {
			result.Request.BearerExpiresAt = expiry.UTC().Format(time.RFC3339)
		}
	}

	secrets := probeSecrets(connection, rec.exchanges)
	if last != nil {
		result.Endpoint = last.url
		if last.err == nil {
			code := last.status
			result.HTTPCode = &code
		}
	}

	// A 2xx without prose (a reasoning model out of its tiny budget) still
	// proves the connection works.
	modelAnswered := last != nil && !last.token() && last.err == nil && last.status < 300
	if err == nil || (errors.Is(err, ErrNoAnswer) && modelAnswered) {
		result.OK = true
		if response.Model != "" {
			result.Model = response.Model
		}
		result.Answer = truncate(maskAll(response.Message, secrets), 200)
		return result
	}

	result.Step = ProbeStepModel
	switch {
	case last == nil:
		// Nothing left the server (e.g. unusable OIDC credentials).
		if connection.IsOIDC() {
			result.Step = ProbeStepToken
		}
		result.Body = maskAll(strings.TrimPrefix(err.Error(), "ai: "), secrets)
	case last.token():
		result.Step = ProbeStepToken
		fallthrough
	default:
		if last.err != nil {
			result.Body = maskAll(last.err.Error(), secrets)
		} else if len(bytes.TrimSpace(last.response)) > 0 {
			result.Body = truncate(maskAll(string(last.response), secrets), probeBodyLimit)
		} else {
			result.Body = maskAll(strings.TrimPrefix(err.Error(), "ai: "), secrets)
		}
	}
	return result
}

// probeSecrets is every value never to show in a body, a log or a notice: the
// connection's static secrets, plus the Bearers and assertions of this test.
func probeSecrets(connection models.AIConnection, exchanges []*exchange) []string {
	secrets := []string{connection.Token, connection.Credentials, connection.P12Password}
	for _, header := range connection.Headers {
		secrets = append(secrets, header.Value)
	}
	for _, ex := range exchanges {
		if bearer, ok := strings.CutPrefix(ex.header.Get("Authorization"), "Bearer "); ok {
			secrets = append(secrets, bearer)
		}
		if ex.token() {
			if form, err := url.ParseQuery(string(ex.body)); err == nil {
				secrets = append(secrets, form.Get("client_assertion"))
			}
		}
	}
	return secrets
}

// MaskSecrets masks every secret of connection (key, credentials, P12
// password, header values) in text.
func MaskSecrets(text string, connection models.AIConnection) string {
	return maskAll(text, probeSecrets(connection, nil))
}

// maskAll replaces each secret (long enough to be one) with ***.
func maskAll(text string, secrets []string) string {
	// Longest first, so a secret containing another is masked whole.
	sorted := append([]string(nil), secrets...)
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i]) > len(sorted[j]) })
	for _, secret := range sorted {
		if len(strings.TrimSpace(secret)) < 4 {
			continue
		}
		text = strings.ReplaceAll(text, secret, "***")
	}
	return text
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "..."
}

// modelProbeRequest is the request to the model with the static secrets as
// placeholders and the OIDC Bearer in clear.
func modelProbeRequest(ex *exchange, connection models.AIConnection) *ProbeRequest {
	extra := map[string]string{}
	for _, header := range connection.Headers {
		extra[strings.ToLower(strings.TrimSpace(header.Name))] = strings.TrimSpace(header.Name)
	}
	headers := map[string]string{}
	for name, values := range ex.header {
		value := strings.Join(values, ", ")
		lower := strings.ToLower(name)
		switch {
		case lower == "authorization":
			if !connection.IsOIDC() {
				value = "Bearer <API key>"
			}
		case lower == "x-api-key" || lower == "x-goog-api-key" || lower == "x-auth-token":
			value = "<API key>"
		case extra[lower] != "":
			value = "<value of " + extra[lower] + ">"
		}
		headers[name] = value
	}
	return &ProbeRequest{Method: ex.method, URL: ex.url, Headers: headers,
		Body: maskAll(string(ex.body), []string{connection.Token, connection.Credentials, connection.P12Password})}
}

// tokenProbeRequest is the OIDC token request as sent: its form carries no
// static secret, only the short-lived signed assertion, shown in clear.
func tokenProbeRequest(ex *exchange) *ProbeRequest {
	headers := map[string]string{}
	for name, values := range ex.header {
		headers[name] = strings.Join(values, ", ")
	}
	return &ProbeRequest{Method: ex.method, URL: ex.url, Headers: headers, Body: string(ex.body)}
}

// expiry is when the single cached token of a probe client expires (zero when
// there is none).
func (t *oidcTokens) expiry() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, e := range t.entries {
		e.mu.Lock()
		expiry := e.expiry
		e.mu.Unlock()
		return expiry
	}
	return time.Time{}
}
