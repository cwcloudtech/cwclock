// Package contact forwards CWClock's contact form submissions to CWCloud's
// contact-request API (POST {apiURL}/v1/contactreq).
package contact

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"cwclock-api/internal/utils"
)

// request is the JSON body CWCloud's /v1/contactreq expects. Unlike every
// other CWCloud API call this app makes, it takes no X-Api-Key/X-Auth-Token
// header at all - id (the contact form's uuid, see Client.formID) is what
// scopes the submission on CWCloud's side instead.
type request struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Subject   string `json:"subject"`
	Message   string `json:"message"`
	Name      string `json:"name,omitempty"`
	Firstname string `json:"firstname,omitempty"`
}

// Submission is one contact form submission to send.
type Submission struct {
	Email     string
	Subject   string
	Message   string
	Name      string
	Firstname string
	// ClientIP is the caller's IP address, forwarded to CWCloud via the
	// X-Client-IP header rather than the JSON body - see ResolveClientIP,
	// which callers should use to fill this in.
	ClientIP string
}

// X-Real-IP and X-Forwarded-By are the incoming request headers
// ResolveClientIP reads the caller's IP from - already set by the reverse
// proxy, so the contact form itself never needs to supply one.
const (
	headerXRealIP      = "X-Real-IP"
	headerXForwardedBy = "X-Forwarded-By"
	headerXClientIP    = "X-Client-IP"
)

// ResolveClientIP determines the X-Client-IP header value to forward to
// CWCloud's contact-request API from the incoming request's X-Real-IP
// header, falling back to X-Forwarded-By when that's blank too.
func ResolveClientIP(r *http.Request) string {
	if r == nil {
		return utils.EMPTY
	}
	if realIP := r.Header.Get(headerXRealIP); utils.IsNotBlank(realIP) {
		slog.Info("contact form client ip from header", "header", headerXRealIP, "ip", realIP)
		return realIP
	}
	forwardedBy := r.Header.Get(headerXForwardedBy)
	slog.Info("contact form client ip from header", "header", headerXForwardedBy, "ip", forwardedBy)
	return forwardedBy
}

// APIError is returned by Send when CWCloud's contact-request API responds
// with a non-2xx status. Code is CWCloud's own i18n_code from the response
// body (e.g. "cf_rate_limiting", "message_too_short", "gibberish") - it's
// optional, so a well-formed error response may still leave Code blank;
// callers must handle that rather than assuming it's always set.
type APIError struct {
	StatusCode int
	Code       string
}

func (e *APIError) Error() string {
	if utils.IsNotBlank(e.Code) {
		return fmt.Sprintf("cwcloud contact api returned status %d (code %q)", e.StatusCode, e.Code)
	}
	return fmt.Sprintf("cwcloud contact api returned status %d", e.StatusCode)
}

// Client posts contact form submissions to CWCloud's contact-request API.
type Client struct {
	apiURL string
	formID string
	client *http.Client
}

// New builds a Client for the given CWCloud API base URL and contact form
// id (CWCLOUD_CONTACT_FORM_ID). formID may be blank - see Configured.
func New(apiURL, formID string) *Client {
	return &Client{apiURL: apiURL, formID: formID, client: &http.Client{Timeout: 15 * time.Second}}
}

// FormID is the CWCloud contact form id submissions go to (CWCloud resolves
// the real recipient from it).
func (c *Client) FormID() string { return c.formID }

// Outcome names a Send result for the contact notice: "200" when it went
// through, CWCloud's status when it refused, "unreachable" otherwise.
func Outcome(err error) string {
	var apiErr *APIError
	switch {
	case err == nil:
		return "200"
	case errors.As(err, &apiErr):
		return strconv.Itoa(apiErr.StatusCode)
	default:
		return "unreachable"
	}
}

// Configured reports whether a contact form id is set. Callers should check
// this before calling Send and reject the request themselves (see
// ai-instruct-54: "If this variable is not set, a 405 error will be sent")
// rather than relying on Send to fail.
func (c *Client) Configured() bool {
	return utils.IsNotBlank(c.formID) && utils.IsNotBlank(c.apiURL)
}

// Send posts one contact form submission. Returns an error if the request
// couldn't be built/sent or CWCloud's API responded with a non-2xx status -
// unlike internal/email, this is a live user-facing form, so failures are
// surfaced to the caller rather than best-effort swallowed.
func (c *Client) Send(ctx context.Context, s Submission) error {
	payload := request{
		ID: c.formID, Email: s.Email, Subject: s.Subject, Message: s.Message,
		Name: s.Name, Firstname: s.Firstname,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal contact request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL+"/v1/contactreq", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to build contact request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if utils.IsNotBlank(s.ClientIP) {
		req.Header.Set(headerXClientIP, s.ClientIP)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("cwcloud contact api is not available: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		// Best-effort: CWCloud's i18n_code is optional and the body isn't
		// guaranteed to even be JSON, so a decode failure just leaves Code
		// blank rather than masking the real StatusCode-based error.
		var errBody struct {
			I18nCode string `json:"i18n_code"`
		}
		if raw, readErr := io.ReadAll(resp.Body); readErr == nil {
			_ = json.Unmarshal(raw, &errBody)
		}
		return &APIError{StatusCode: resp.StatusCode, Code: errBody.I18nCode}
	}
	return nil
}
