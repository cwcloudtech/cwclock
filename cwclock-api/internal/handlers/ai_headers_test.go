package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwclock-api/internal/models"
)

func TestNormalizeHeaders(t *testing.T) {
	stored := &models.AIConnection{Headers: []models.AIHeader{
		{Name: "X-Tenant", Value: "acme", HasValue: true},
		{Name: "X-Route", Value: "eu", HasValue: true},
	}}

	// Absent: a client that does not know the field keeps the stored list.
	got, ok := normalizeHeaders(httptest.NewRecorder(), nil, stored)
	if !ok || len(got) != 2 || got[0].Value != "acme" {
		t.Fatalf("absent headers = %+v %v", got, ok)
	}
	if got, ok = normalizeHeaders(httptest.NewRecorder(), nil, nil); !ok || got != nil {
		t.Fatalf("absent headers on create = %+v %v", got, ok)
	}

	// A blank value keeps the stored one (case-insensitive name), a new value
	// replaces it, a header left out is removed.
	sent := []aiHeaderPayload{{Name: " x-tenant ", Value: ""}, {Name: "X-New", Value: "v"}}
	got, ok = normalizeHeaders(httptest.NewRecorder(), &sent, stored)
	if !ok || len(got) != 2 || got[0].Name != "x-tenant" || got[0].Value != "acme" || got[1].Value != "v" {
		t.Fatalf("resolved headers = %+v %v", got, ok)
	}

	// An empty list clears them.
	empty := []aiHeaderPayload{}
	if got, ok = normalizeHeaders(httptest.NewRecorder(), &empty, stored); !ok || len(got) != 0 {
		t.Fatalf("cleared headers = %+v %v", got, ok)
	}

	refusals := map[string][]aiHeaderPayload{
		codeAIHeaderReserved:  {{Name: "authorization", Value: "x"}},
		codeAIHeaderName:      {{Name: "bad name", Value: "x"}},
		codeAIHeaderDuplicate: {{Name: "X-A", Value: "1"}, {Name: "x-a", Value: "2"}},
		codeAIHeaderValue:     {{Name: "X-A", Value: "secret\r\nX-B: 1"}},
		codeAIHeadersTooMany:  make([]aiHeaderPayload, 21),
	}
	for i := range refusals[codeAIHeadersTooMany] {
		refusals[codeAIHeadersTooMany][i] = aiHeaderPayload{Name: "X-" + strings.Repeat("h", i+1), Value: "v"}
	}
	for code, headers := range refusals {
		rec := httptest.NewRecorder()
		if _, ok := normalizeHeaders(rec, &headers, nil); ok {
			t.Errorf("%s: accepted", code)
			continue
		}
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), code) {
			t.Errorf("%s: status %d body %s", code, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: the refusal echoes a value: %s", code, rec.Body.String())
		}
	}
}
