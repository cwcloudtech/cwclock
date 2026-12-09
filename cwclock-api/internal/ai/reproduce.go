package ai

// "Request to reproduce" a failed chat prompt (global/ai-instruct-5): the chat
// attaches a Trace to the context of its calls to the provider, the client
// records on it every request actually sent (model and OIDC token requests),
// and on a failure the handler turns the last ones into replayable requests
// where EVERY secret is replaced by MaskedSecret: the auth headers, every
// extra header value, a key in the query string, and in the body (tools
// payload included) the connection's own secrets, the prompt's ai-agent-*
// tool key and any JSON field whose name says it's a secret.
//
// Unlike the probe (ai-instruct-3), nothing is shown in clear. The requests go
// back to the prompt's caller only, never into a log line or a notification.

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"

	"cwclock-api/internal/models"
)

// MaskedSecret replaces every secret of a request to reproduce.
const MaskedSecret = "*******"

// ReproduceRequest is a request as sent, with its secrets masked.
type ReproduceRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// Trace records the requests of one chat prompt. Only the last model request
// and the last token request are kept: the failing call is the last one sent.
type Trace struct {
	mu    sync.Mutex
	last  *exchange
	model *exchange
	token *exchange
}

type traceKey struct{}

// WithTrace returns a context whose provider calls are recorded on the
// returned Trace.
func WithTrace(ctx context.Context) (context.Context, *Trace) {
	trace := &Trace{}
	return context.WithValue(ctx, traceKey{}, trace), trace
}

func traceFrom(ctx context.Context) *Trace {
	trace, _ := ctx.Value(traceKey{}).(*Trace)
	return trace
}

func (t *Trace) add(ex *exchange) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.last = ex
	if ex.token() {
		t.token = ex
	} else {
		t.model = ex
	}
}

// httpFor is the HTTP client of a call made with ctx: c.http, through a
// recording transport when ctx carries a Trace.
func (c *Client) httpFor(ctx context.Context) *http.Client {
	trace := traceFrom(ctx)
	if trace == nil {
		return c.http
	}
	base := c.http.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	return &http.Client{Timeout: c.http.Timeout, Transport: &tracer{base: base, trace: trace}}
}

// tracer is a RoundTripper recording the requests sent on a Trace. The answer
// is not kept: the error the client returns already carries it.
type tracer struct {
	base  http.RoundTripper
	trace *Trace
}

func (t *tracer) RoundTrip(req *http.Request) (*http.Response, error) {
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
	t.trace.add(ex)
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		ex.err = err
	}
	return resp, err
}

// Failed is the request to reproduce of the call that failed — the model
// request, or the OIDC token request when that one failed (then model is the
// last model request of the prompt, if any) — masked with the connection's
// secrets and extra (e.g. the prompt's tool key). Both nil when nothing was
// sent (the failure is not the provider's).
func (t *Trace) Failed(connection models.AIConnection, extra ...string) (model, token *ReproduceRequest) {
	if t == nil {
		return nil, nil
	}
	t.mu.Lock()
	last, lastModel, lastToken := t.last, t.model, t.token
	t.mu.Unlock()
	if last == nil {
		return nil, nil
	}
	secrets := reproduceSecrets(connection, extra, lastModel, lastToken)
	if lastModel != nil {
		model = maskedRequest(lastModel, connection, secrets)
	}
	if last.token() {
		token = maskedRequest(lastToken, connection, secrets)
	}
	return model, token
}

// MaskBody masks a provider's answer (or an error message) for the chat's
// troubleshooting console like the request to reproduce: secret-named JSON
// fields, the connection's secrets, extra (the tool key), the Bearer /
// assertion sent and anything looking like a tool key, all as MaskedSecret.
func (t *Trace) MaskBody(connection models.AIConnection, text string, extra ...string) string {
	var lastModel, lastToken *exchange
	if t != nil {
		t.mu.Lock()
		lastModel, lastToken = t.model, t.token
		t.mu.Unlock()
	}
	return maskText(maskJSONFields(text), reproduceSecrets(connection, extra, lastModel, lastToken))
}

// reproduceSecrets is every value to mask wherever it shows up: the
// connection's static secrets, extra, and the Bearer / assertion sent.
func reproduceSecrets(connection models.AIConnection, extra []string, exchanges ...*exchange) []string {
	secrets := append([]string{connection.Token, connection.Credentials, connection.P12Password}, extra...)
	for _, header := range connection.Headers {
		secrets = append(secrets, header.Value)
	}
	for _, ex := range exchanges {
		if ex == nil {
			continue
		}
		for name, values := range ex.header {
			if secretHeader(name) {
				for _, value := range values {
					secrets = append(secrets, value)
					if _, bearer, ok := strings.Cut(value, " "); ok {
						secrets = append(secrets, bearer)
					}
				}
			}
		}
	}
	// Longest first, so a secret containing another is masked whole.
	kept := secrets[:0]
	for _, secret := range secrets {
		if len(strings.TrimSpace(secret)) >= 4 {
			kept = append(kept, secret)
		}
	}
	sort.Slice(kept, func(i, j int) bool { return len(kept[i]) > len(kept[j]) })
	return kept
}

// secretHeaders are the headers carrying a key, a token or a secret.
var secretHeaders = map[string]bool{
	"authorization": true, "proxy-authorization": true, "x-api-key": true, "x-goog-api-key": true,
	"api-key": true, "x-auth-token": true, "x-litellm-api-key": true, "cookie": true,
}

func secretHeader(name string) bool {
	return secretHeaders[strings.ToLower(strings.TrimSpace(name))]
}

// secretNames are the (lowercased, without - and _) field names of a secret;
// any name ending with one of secretSuffixes is one too.
var (
	secretNames = map[string]bool{
		"apikey": true, "key": true, "token": true, "secret": true, "password": true, "passwd": true,
		"authorization": true, "bearer": true, "assertion": true, "clientassertion": true,
		"credentials": true, "privatekey": true, "p12password": true, "cookie": true,
	}
	secretSuffixes = []string{"token", "secret", "password", "apikey", "privatekey"}
)

// SecretName reports whether a JSON field, a form field or a query parameter
// named name carries a secret (api_key, x-auth-token, access_token...).
func SecretName(name string) bool {
	norm := strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(strings.TrimSpace(name)))
	if secretNames[norm] {
		return true
	}
	for _, suffix := range secretSuffixes {
		if strings.HasSuffix(norm, suffix) {
			return true
		}
	}
	return false
}

// maskedRequest is ex with every secret replaced by MaskedSecret.
func maskedRequest(ex *exchange, connection models.AIConnection, secrets []string) *ReproduceRequest {
	extra := map[string]bool{}
	for _, header := range connection.Headers {
		extra[strings.ToLower(strings.TrimSpace(header.Name))] = true
	}
	headers := map[string]string{}
	for name, values := range ex.header {
		value := strings.Join(values, ", ")
		lower := strings.ToLower(name)
		switch {
		case secretHeader(lower):
			// Keep the scheme (Bearer, Basic...) so the request still reads right.
			if scheme, _, ok := strings.Cut(value, " "); ok && !strings.ContainsAny(scheme, "=:") {
				value = scheme + " " + MaskedSecret
			} else {
				value = MaskedSecret
			}
		case extra[lower]:
			value = MaskedSecret
		default:
			value = maskText(value, secrets)
		}
		headers[name] = value
	}
	body := string(ex.body)
	if ex.token() {
		body = maskForm(body)
	} else {
		body = maskJSONFields(body)
	}
	return &ReproduceRequest{Method: ex.method, URL: maskText(maskURL(ex.url), secrets), Headers: headers,
		Body: maskText(body, secrets)}
}

// agentKey is the per-prompt tool key's name or value (ai-agent-xxxxxx...).
var agentKey = regexp.MustCompile(models.AIToolKeyPrefix + `[A-Za-z0-9_\-]+`)

// maskText replaces each secret, and anything looking like a tool key.
func maskText(text string, secrets []string) string {
	for _, secret := range secrets {
		text = strings.ReplaceAll(text, secret, MaskedSecret)
	}
	return agentKey.ReplaceAllString(text, MaskedSecret)
}

// maskPairs masks the value of each name=value pair of a query string or a
// form whose name is a secret, leaving the rest byte for byte.
func maskPairs(pairs string) string {
	parts := strings.Split(pairs, "&")
	for i, part := range parts {
		if name, _, ok := strings.Cut(part, "="); ok && SecretName(name) {
			parts[i] = name + "=" + MaskedSecret
		}
	}
	return strings.Join(parts, "&")
}

// maskURL masks a key in the query string (e.g. Gemini's ?key=).
func maskURL(raw string) string {
	base, query, ok := strings.Cut(raw, "?")
	if !ok {
		return raw
	}
	query, fragment, hasFragment := strings.Cut(query, "#")
	out := base + "?" + maskPairs(query)
	if hasFragment {
		out += "#" + fragment
	}
	return out
}

// maskForm masks the client secret, assertion or password of a token request.
func maskForm(body string) string { return maskPairs(body) }

// jsonFields match a JSON string field "name": "value" at escaping depth 0
// (the body itself), 1 (a JSON inside a string: tool call arguments, a tool
// result), 2 and 3 (a JSON inside one of those: an API body in a tool result).
// Values with a quote or a backslash are left to the known-secret masking.
var jsonFields = func() []*regexp.Regexp {
	var out []*regexp.Regexp
	for depth := 0; depth < 4; depth++ {
		q := regexp.QuoteMeta(strings.Repeat(`\`, (1<<depth)-1) + `"`)
		out = append(out, regexp.MustCompile(q+`([A-Za-z0-9_\-]{1,64})`+q+`(\s*:\s*)`+q+`([^"\\]*)`+q))
	}
	return out
}()

// maskJSONFields masks the string value of every field whose name is a
// secret's, leaving the body as sent otherwise (field order, spacing).
func maskJSONFields(body string) string {
	for _, field := range jsonFields {
		body = field.ReplaceAllStringFunc(body, func(match string) string {
			groups := field.FindStringSubmatchIndex(match)
			if !SecretName(match[groups[2]:groups[3]]) || groups[6] == groups[7] {
				return match
			}
			return match[:groups[6]] + MaskedSecret + match[groups[7]:]
		})
	}
	return body
}
