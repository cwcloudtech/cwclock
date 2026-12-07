package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwclock-api/internal/models"
)

func TestValidateHeaders(t *testing.T) {
	h := func(name, value string) models.AIHeader { return models.AIHeader{Name: name, Value: value} }
	ok := []models.AIHeader{h("X-Tenant", "acme"), h("X-Trace_Id.1", ""), h("x-routing!", "a b")}
	if err := ValidateHeaders(ok); err != nil {
		t.Fatalf("valid headers refused: %v", err)
	}
	if err := ValidateHeaders(nil); err != nil {
		t.Fatalf("no headers refused: %v", err)
	}
	tooMany := make([]models.AIHeader, MaxExtraHeaders+1)
	for i := range tooMany {
		tooMany[i] = h("X-H"+strings.Repeat("a", i+1), "v")
	}
	cases := map[string]struct {
		headers []models.AIHeader
		reason  string
	}{
		"empty name":      {[]models.AIHeader{h("", "v")}, HeaderErrName},
		"space in name":   {[]models.AIHeader{h("X Tenant", "v")}, HeaderErrName},
		"colon in name":   {[]models.AIHeader{h("X-Tenant:", "v")}, HeaderErrName},
		"authorization":   {[]models.AIHeader{h("AUTHORIZATION", "v")}, HeaderErrReserved},
		"x-api-key":       {[]models.AIHeader{h("X-Api-Key", "v")}, HeaderErrReserved},
		"x-goog-api-key":  {[]models.AIHeader{h("x-goog-api-key", "v")}, HeaderErrReserved},
		"anthropic":       {[]models.AIHeader{h("Anthropic-Version", "v")}, HeaderErrReserved},
		"content-type":    {[]models.AIHeader{h("content-type", "v")}, HeaderErrReserved},
		"accept":          {[]models.AIHeader{h("Accept", "v")}, HeaderErrReserved},
		"x-auth-token":    {[]models.AIHeader{h("X-AUTH-TOKEN", "v")}, HeaderErrReserved},
		"duplicate":       {[]models.AIHeader{h("X-Tenant", "a"), h("x-tenant", "b")}, HeaderErrDuplicate},
		"CR in value":     {[]models.AIHeader{h("X-Tenant", "a\rb")}, HeaderErrValue},
		"LF in value":     {[]models.AIHeader{h("X-Tenant", "a\nInjected: 1")}, HeaderErrValue},
		"more than limit": {tooMany, HeaderErrTooMany},
	}
	for label, c := range cases {
		err := ValidateHeaders(c.headers)
		var refused ErrHeader
		if !errors.As(err, &refused) || refused.Reason != c.reason {
			t.Errorf("%s: err = %v, want reason %s", label, err, c.reason)
		}
		if err != nil && strings.Contains(err.Error(), "Injected") {
			t.Errorf("%s: the error echoes the value: %v", label, err)
		}
	}
	if err := ValidateHeaders(tooMany[:MaxExtraHeaders]); err != nil {
		t.Errorf("exactly %d headers refused: %v", MaxExtraHeaders, err)
	}
}

// Every format sends the extra headers to the model API, and the client's own
// authentication headers can't be overridden (even if a reserved header slipped
// past validation).
func TestExtraHeadersSentAndAuthNotOverridable(t *testing.T) {
	extra := []models.AIHeader{
		{Name: "X-Tenant", Value: "acme"},
		{Name: "Authorization", Value: "Bearer evil"},
		{Name: "x-api-key", Value: "evil"},
		{Name: "x-goog-api-key", Value: "evil"},
		{Name: "X-Auth-Token", Value: "evil"},
		{Name: "Content-Type", Value: "text/plain"},
	}
	cases := []struct {
		format string
		check  func(r *http.Request) string
		reply  string
	}{
		{models.AIFormatOpenAI, func(r *http.Request) string { return r.Header.Get("Authorization") }, `{"choices":[{"message":{"content":"ok"}}]}`},
		{models.AIFormatAnthropic, func(r *http.Request) string { return r.Header.Get("x-api-key") }, `{"content":[{"type":"text","text":"ok"}]}`},
		{models.AIFormatGemini, func(r *http.Request) string { return r.Header.Get("x-goog-api-key") }, `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`},
		{models.AIFormatCWCloud, func(r *http.Request) string { return r.Header.Get("X-Auth-Token") }, `{"status":"ok","response":"ok"}`},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("X-Tenant"); got != "acme" {
				t.Errorf("%s: X-Tenant = %q", c.format, got)
			}
			if got := c.check(r); got != "sk-real" && got != "Bearer sk-real" {
				t.Errorf("%s: auth header = %q", c.format, got)
			}
			if got := r.Header.Get("Content-Type"); got != "application/json" {
				t.Errorf("%s: Content-Type = %q", c.format, got)
			}
			for _, values := range r.Header {
				for _, value := range values {
					if strings.Contains(value, "evil") {
						t.Errorf("%s: a reserved extra header got through: %v", c.format, r.Header)
					}
				}
			}
			_, _ = w.Write([]byte(c.reply))
		}))
		connection := models.AIConnection{Provider: c.format, Format: c.format, BaseURL: srv.URL, Model: "m",
			Token: "sk-real", Headers: extra}
		resp, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}})
		if err != nil || resp.Message != "ok" {
			t.Errorf("%s: %v %+v", c.format, err, resp)
		}
		srv.Close()
	}
}

// The extra headers go to the gateway of a litellm-oidc-pkjwt connection, never
// to its OIDC token endpoint.
func TestExtraHeadersNotSentToOIDCTokenEndpoint(t *testing.T) {
	_, bundle := testP12(t, "secret")
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tenant") != "" {
			t.Errorf("the extra header reached the token endpoint")
		}
		_, _ = w.Write([]byte(`{"access_token":"at","expires_in":3600}`))
	}))
	defer idp.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tenant") != "acme" || r.Header.Get("Authorization") != "Bearer at" {
			t.Errorf("gateway headers = %v", r.Header)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer gateway.Close()

	connection := models.AIConnection{
		Provider: models.AIFormatLiteLLMOIDC, Format: models.AIFormatLiteLLMOIDC, BaseURL: gateway.URL, Model: "m",
		Credentials: credentialsJSON(t, bundle, nil),
		OIDC:        &models.AIConnectionOIDC{Standard: models.AIStandardOpenAI, TokenURL: idp.URL},
		Headers:     []models.AIHeader{{Name: "X-Tenant", Value: "acme"}},
	}
	resp, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}})
	if err != nil || resp.Message != "ok" {
		t.Fatalf("%v %+v", err, resp)
	}
}

// A refusal echoing the secrets has them masked in the error.
func TestRefusalMasksSecrets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"bad key sk-real-123 for tenant-secret-xyz"}`))
	}))
	defer srv.Close()
	for _, format := range []string{models.AIFormatOpenAI, models.AIFormatCWCloud} {
		connection := models.AIConnection{Provider: format, Format: format, BaseURL: srv.URL, Model: "m",
			Token: "sk-real-123", Headers: []models.AIHeader{{Name: "X-Tenant", Value: "tenant-secret-xyz"}}}
		_, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}})
		var refused ErrRefused
		if !errors.As(err, &refused) {
			t.Fatalf("%s: err = %v", format, err)
		}
		if strings.Contains(refused.Detail, "sk-real-123") || strings.Contains(refused.Detail, "tenant-secret-xyz") ||
			!strings.Contains(refused.Detail, "***") {
			t.Errorf("%s: detail not masked: %q", format, refused.Detail)
		}
	}
}

func TestClearSecretsKeepsHeaderNames(t *testing.T) {
	connection := models.AIConnection{Token: "t", Headers: []models.AIHeader{{Name: "X-Tenant", Value: "acme", HasValue: true}}}
	stored := connection.Headers
	connection.ClearSecrets()
	if len(connection.Headers) != 1 || connection.Headers[0].Name != "X-Tenant" ||
		connection.Headers[0].Value != "" || !connection.Headers[0].HasValue {
		t.Errorf("headers after ClearSecrets = %+v", connection.Headers)
	}
	if stored[0].Value != "acme" {
		t.Errorf("ClearSecrets mutated the original slice")
	}
}
