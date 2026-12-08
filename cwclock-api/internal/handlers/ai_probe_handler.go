package handlers

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"cwclock-api/internal/ai"
	"cwclock-api/internal/middleware"
	"cwclock-api/internal/models"
)

// "Test the connection" + failure notices (global/ai-instruct-3).

// noticeBodyLimit is how much of a refusal's body goes into a log line or a
// Discord notice.
const noticeBodyLimit = 2000

// aiTestPayload is a create/update payload plus the id of the subscription
// being edited, whose stored secrets fill the blank ones.
type aiTestPayload struct {
	aiConnectionPayload
	ID string `json:"id,omitempty"`
}

// TestConnection sends one minimal request to the model with the settings of
// the form (unsaved), through the same path as a prompt, and says how it went.
// Same authorization as a save: the caller's own subscription only (404
// otherwise). Validation refusals are the save's 400s; a provider failure is a
// 200 with ok=false, the step, the HTTP code and the masked body.
func (h *AIHandler) TestConnection(w http.ResponseWriter, r *http.Request) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return
	}
	var p aiTestPayload
	if !decodeAIBody(w, r, &p) {
		return
	}
	var stored *models.AIConnection
	if id := strings.TrimSpace(p.ID); id != "" {
		connection, err := h.connections.FindByID(r.Context(), id)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if connection.OwnerID != userID {
			writeError(w, http.StatusNotFound, "Connection not found", CodeNotFound)
			return
		}
		stored = &connection
	}
	provider, ok := h.findProvider(w, r, p.Provider)
	if !ok {
		return
	}
	h.probe(w, r, provider, p.aiConnectionPayload, stored)
}

// probe validates the payload like a save, fills the blank secrets from the
// stored subscription, and runs the test.
func (h *AIHandler) probe(w http.ResponseWriter, r *http.Request, provider models.AIProvider,
	p aiConnectionPayload, stored *models.AIConnection) {
	connection, ok := h.normalizeWith(w, provider, p, stored)
	if !ok {
		return
	}
	connection.Format = provider.Format
	if stored != nil {
		connection.ID, connection.OwnerID = stored.ID, stored.OwnerID
		if connection.Token == "" {
			connection.Token = stored.Token
		}
		if strings.TrimSpace(connection.Credentials) == "" {
			connection.Credentials = stored.Credentials
		}
		if connection.P12Password == "" {
			connection.P12Password = stored.P12Password
		}
	}
	if !connection.IsOIDC() && !connection.IsLiteLLM() && strings.TrimSpace(connection.Token) == "" {
		writeError(w, http.StatusBadRequest, "A key is required", codeAIKeyRequired)
		return
	}

	result := h.client.Probe(r.Context(), connection)
	result.Cid = middleware.CIDFromContext(r.Context())
	if !result.OK {
		h.noticeTestFailure(r, connection, result)
	}
	writeJSON(w, http.StatusOK, result)
}

// alert posts a notice: through the test hook when set, else to Discord
// (best-effort, off the request path).
func (h *AIHandler) alert(text string) {
	if h.notice != nil {
		h.notice(text)
		return
	}
	notifyDiscord(h.disc, text)
}

func subscriptionName(name, provider string) string {
	if strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return provider
}

// noticeTestFailure logs and notifies a failed test. Never the request
// object: the body is already masked (static secrets, Bearer and assertion),
// and the whole notice is masked again against the connection's secrets.
func (h *AIHandler) noticeTestFailure(r *http.Request, connection models.AIConnection, result ai.ProbeResult) {
	code := "none (network error)"
	if result.HTTPCode != nil {
		code = fmt.Sprint(*result.HTTPCode)
	}
	body := truncateNotice(ai.MaskSecrets(result.Body, connection))
	name := subscriptionName(connection.Name, connection.Provider)
	slog.Warn("ai: connection test failed", "by", actingEmail(r), "subscription", name,
		"provider", connection.Provider, "endpoint", result.Endpoint, "step", result.Step,
		"http_code", code, "body", body, "cid", result.Cid)
	h.alert(ai.MaskSecrets(fmt.Sprintf("[AI] :warning: %s tested the AI subscription %q (%s): failed at the %s step — %s answered HTTP %s — cid %s\n%s",
		actingEmail(r), name, connection.Provider, result.Step, result.Endpoint, code, result.Cid, body), connection))
}

// truncateNotice keeps a notice's body readable in Discord.
func truncateNotice(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > noticeBodyLimit {
		return text[:noticeBodyLimit] + "..."
	}
	return text
}

// saveCapture records a save's answer so that a refusal can be notified. It
// forwards the 5xx cause to the error alert like the writer it wraps.
type saveCapture struct {
	http.ResponseWriter
	status      int
	body        bytes.Buffer
	serverError string
}

func (c *saveCapture) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *saveCapture) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if c.status >= 400 && c.body.Len() < 8<<10 {
		c.body.Write(b)
	}
	return c.ResponseWriter.Write(b)
}

func (c *saveCapture) ReportServerError(detail string) {
	c.serverError = detail
	if reporter, ok := c.ResponseWriter.(middleware.ServerErrorReporter); ok {
		reporter.ReportServerError(detail)
	}
}

// noticeSaveFailure logs and notifies a refused or failed create/update, the
// payload's secrets masked.
func (h *AIHandler) noticeSaveFailure(r *http.Request, action string, p aiConnectionPayload, c *saveCapture) {
	if c.status < 400 || c.status == http.StatusUnauthorized {
		return
	}
	secrets := models.AIConnection{Token: p.Token, Credentials: p.Credentials, P12Password: p.P12Password}
	if p.Headers != nil {
		for _, header := range *p.Headers {
			secrets.Headers = append(secrets.Headers, models.AIHeader{Name: header.Name, Value: header.Value})
		}
	}
	body := strings.TrimSpace(c.body.String())
	if c.serverError != "" {
		body += "\n" + c.serverError
	}
	body = truncateNotice(ai.MaskSecrets(body, secrets))
	cid := middleware.CIDFromContext(r.Context())
	name := subscriptionName(p.Name, p.Provider)
	endpoint := strings.TrimSpace(p.BaseURL)
	if endpoint == "" {
		endpoint = "(provider default)"
	}
	slog.Warn("ai: subscription save failed", "action", action, "by", actingEmail(r), "subscription", name,
		"provider", p.Provider, "endpoint", endpoint, "http_code", c.status, "body", body, "cid", cid)
	h.alert(ai.MaskSecrets(fmt.Sprintf("[AI] :warning: %s could not %s the AI subscription %q (%s, %s) — HTTP %d — cid %s\n%s",
		actingEmail(r), action, name, p.Provider, endpoint, c.status, cid, body), secrets))
}
