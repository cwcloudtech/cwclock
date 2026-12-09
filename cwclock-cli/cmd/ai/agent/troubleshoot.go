package agent

// Troubleshooting details on a failed AI call (global/ai-instruct-6, port of
// cwclock-api's ai-instruct-5 "request to reproduce"): when the provider (the
// model, or the OIDC token endpoint) answers an error, or can't be reached,
// the agent returns a *ProviderError carrying the provider's HTTP code (none
// on a network error), the endpoint, the step (model | token), the provider's
// answer, and the request actually sent, ready to be replayed with curl.
//
// EVERY secret is written MaskedSecret: the auth headers (Authorization keeps
// its scheme: "Bearer *******"), every AI_PROVIDER_ADDITIONAL_HEADERS value, a
// key in the query string (Gemini's ?key=), secret-named JSON fields of the
// body (tools payload included, also inside JSON-encoded tool arguments and
// results), Bearer values, the configured API key / Bearer / signed assertion
// wherever they show up, and the token form's client_assertion / secret.
//
// The masking, the curl / raw builders and the details text are pure
// functions.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// MaskedSecret replaces every secret of the troubleshooting details.
const MaskedSecret = "*******"

const (
	// StepModel is a failed call to the model.
	StepModel = "model"
	// StepToken is a failed OIDC token request (litellm-oidc-pkjwt).
	StepToken = "token"
)

// ReproduceRequest is a request as sent to the provider, secrets masked.
// Form is set for the OIDC token request (application/x-www-form-urlencoded).
type ReproduceRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	Form    map[string]string `json:"form,omitempty"`
}

// Upstream is the provider's side of a failure. HTTPCode is nil on a network
// error (no answer).
type Upstream struct {
	HTTPCode *int   `json:"http_code,omitempty"`
	Endpoint string `json:"endpoint"`
	Step     string `json:"step"`
	Body     string `json:"body"`
}

// ProviderError is a failure of the AI provider, with the details to
// troubleshoot it. Get it with errors.As; any other error is not the
// provider's and has no details.
type ProviderError struct {
	// Message is the error text (secrets masked).
	Message string
	// HTTPCode is the provider's HTTP status, 0 on a network error.
	HTTPCode int
	// Endpoint is the URL called (secrets masked).
	Endpoint string
	// Step is StepModel or StepToken.
	Step string
	// Body is the provider's answer, or the network error (secrets masked).
	Body string
	// Request is the model request that failed (Step == StepModel).
	Request *ReproduceRequest
	// TokenRequest is the OIDC token request that failed (Step == StepToken).
	TokenRequest *ReproduceRequest

	cause error
}

func (e *ProviderError) Error() string { return e.Message }

func (e *ProviderError) Unwrap() error { return e.cause }

// Upstream is the error's upstream object (http_code absent on a network
// error).
func (e *ProviderError) Upstream() Upstream {
	up := Upstream{Endpoint: e.Endpoint, Step: e.Step, Body: e.Body}
	if e.HTTPCode > 0 {
		code := e.HTTPCode
		up.HTTPCode = &code
	}
	return up
}

// Reproduce is the request that failed: the token request when the OIDC
// token call failed, the model request otherwise.
func (e *ProviderError) Reproduce() *ReproduceRequest {
	if e.TokenRequest != nil {
		return e.TokenRequest
	}
	return e.Request
}

// --- building the details ---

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

// secretName reports whether a JSON field, a form field or a query parameter
// named name carries a secret (api_key, x-auth-token, access_token...).
func secretName(name string) bool {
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

// collectSecrets is every value to mask wherever it shows up: the given ones
// (API key, extra header values...) and the values of the secret headers sent
// (the Bearer token / signed JWT included), longest first so a secret
// containing another is masked whole.
func collectSecrets(header http.Header, known ...string) []string {
	secrets := append([]string{}, known...)
	for name, values := range header {
		if !secretHeader(name) {
			continue
		}
		for _, value := range values {
			secrets = append(secrets, value)
			if _, credential, ok := strings.Cut(value, " "); ok {
				secrets = append(secrets, credential)
			}
		}
	}
	kept := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if len(secret) >= 4 {
			kept = append(kept, secret)
			// as it reads inside a JSON string, or a query string
			if escaped, err := json.Marshal(secret); err == nil {
				if inner := string(escaped[1 : len(escaped)-1]); inner != secret {
					kept = append(kept, inner)
				}
			}
			if escaped := url.QueryEscape(secret); escaped != secret {
				kept = append(kept, escaped)
			}
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return len(kept[i]) > len(kept[j]) })
	return kept
}

var (
	// agentKey is a per-prompt tool key (ai-agent-xxxxxx), when a tool result
	// carries one.
	agentKey = regexp.MustCompile(`ai-agent-[A-Za-z0-9_\-]+`)
	// bearerValue is "Bearer <credential>" written in a text or a body.
	bearerValue = regexp.MustCompile(`(?i)\b(bearer)(\s+)[A-Za-z0-9._~+/\-]{8,}=*`)
)

// maskText replaces each secret, any tool key and any Bearer credential.
func maskText(text string, secrets []string) string {
	for _, secret := range secrets {
		text = strings.ReplaceAll(text, secret, MaskedSecret)
	}
	text = agentKey.ReplaceAllString(text, MaskedSecret)
	return bearerValue.ReplaceAllStringFunc(text, func(match string) string {
		groups := bearerValue.FindStringSubmatch(match)
		if strings.HasSuffix(match, MaskedSecret) {
			return match
		}
		return groups[1] + groups[2] + MaskedSecret
	})
}

// maskPairs masks the value of each name=value pair of a query string or a
// form whose name is a secret, leaving the rest byte for byte.
func maskPairs(pairs string) string {
	parts := strings.Split(pairs, "&")
	for i, part := range parts {
		if name, _, ok := strings.Cut(part, "="); ok {
			if decoded, err := url.QueryUnescape(name); err == nil {
				name = decoded
			}
			if secretName(name) {
				parts[i] = part[:strings.Index(part, "=")] + "=" + MaskedSecret
			}
		}
	}
	return strings.Join(parts, "&")
}

// maskURL masks a key in the query string (e.g. Gemini's ?key=) and a
// user:password in the URL.
func maskURL(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.User != nil {
		u.User = url.User(MaskedSecret)
		raw = strings.Replace(u.String(), url.PathEscape(MaskedSecret), MaskedSecret, 1)
	}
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

// jsonFields match a JSON string field "name": "value" at escaping depth 0
// (the body itself), 1 (a JSON inside a string: tool call arguments, a tool
// result), 2 and 3 (a JSON inside one of those). Values with a quote or a
// backslash are left to the known-secret masking.
var jsonFields = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, 4)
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
			if !secretName(match[groups[2]:groups[3]]) || groups[6] == groups[7] {
				return match
			}
			return match[:groups[6]] + MaskedSecret + match[groups[7]:]
		})
	}
	return body
}

// maskBody masks a provider's answer or an error text: secret-named JSON
// fields, the known secrets, tool keys and Bearer values.
func maskBody(text string, secrets []string) string {
	return maskText(maskJSONFields(text), secrets)
}

// maskRequest is the request (as sent: method, URL, headers, body) with every
// secret replaced by MaskedSecret. extraHeaders are the names of the
// additional headers, whose values are all masked. A token request (form
// body) gets its form fields masked and listed in Form.
func maskRequest(method, rawURL string, header http.Header, body []byte, token bool,
	extraHeaders []string, secrets []string) *ReproduceRequest {
	extra := map[string]bool{}
	for _, name := range extraHeaders {
		extra[strings.ToLower(strings.TrimSpace(name))] = true
	}
	headers := map[string]string{}
	for name, values := range header {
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
	out := &ReproduceRequest{Method: method, URL: maskText(maskURL(rawURL), secrets), Headers: headers}
	if token {
		out.Body = maskText(maskPairs(string(body)), secrets)
		if values, err := url.ParseQuery(string(body)); err == nil {
			out.Form = map[string]string{}
			for name, list := range values {
				value := strings.Join(list, ",")
				if secretName(name) {
					value = MaskedSecret
				}
				out.Form[name] = maskText(value, secrets)
			}
		}
	} else {
		out.Body = maskBody(string(body), secrets)
	}
	return out
}

// --- rendering ---

// shellQuote single-quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func sortedHeaderNames(headers map[string]string) []string {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// CurlCommand renders the request as a curl command (single-quote escaped).
func CurlCommand(r *ReproduceRequest) string {
	if r == nil {
		return ""
	}
	method := r.Method
	if method == "" {
		method = http.MethodPost
	}
	parts := []string{"curl -X " + method + " " + shellQuote(r.URL)}
	for _, name := range sortedHeaderNames(r.Headers) {
		parts = append(parts, "-H "+shellQuote(name+": "+r.Headers[name]))
	}
	if r.Body != "" {
		parts = append(parts, "--data-raw "+shellQuote(r.Body))
	}
	return strings.Join(parts, " \\\n  ")
}

// RawRequest renders the request as "METHOD URL", "Name: value" lines, a
// blank line and the body (e.g. for Postman).
func RawRequest(r *ReproduceRequest) string {
	if r == nil {
		return ""
	}
	lines := []string{r.Method + " " + r.URL}
	for _, name := range sortedHeaderNames(r.Headers) {
		lines = append(lines, name+": "+r.Headers[name])
	}
	return strings.Join(lines, "\n") + "\n\n" + r.Body
}

// prettyBody indents a JSON body, returns any other text as is.
func prettyBody(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return "(empty)"
	}
	var out bytes.Buffer
	if json.Valid([]byte(trimmed)) && json.Indent(&out, []byte(trimmed), "", "  ") == nil {
		return out.String()
	}
	return trimmed
}

// FormatProviderError is the troubleshooting text printed under the error in
// a terminal: HTTP code, endpoint, step, the provider's answer (pretty JSON)
// and the curl command to reproduce, secrets masked.
func FormatProviderError(e *ProviderError) string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("--- AI provider troubleshooting ---\n")
	if e.HTTPCode > 0 {
		fmt.Fprintf(&b, "HTTP code: %d\n", e.HTTPCode)
	} else {
		b.WriteString("HTTP code: none (no answer: network error or timeout)\n")
	}
	fmt.Fprintf(&b, "Endpoint: %s\n", e.Endpoint)
	fmt.Fprintf(&b, "Step: %s\n", e.Step)
	if e.HTTPCode > 0 {
		b.WriteString("Response body:\n")
	} else {
		b.WriteString("Error:\n")
	}
	b.WriteString(prettyBody(e.Body) + "\n")
	if r := e.Reproduce(); r != nil {
		fmt.Fprintf(&b, "Request to reproduce (secrets are masked as %s):\n", MaskedSecret)
		b.WriteString(CurlCommand(r) + "\n")
	}
	return b.String()
}
