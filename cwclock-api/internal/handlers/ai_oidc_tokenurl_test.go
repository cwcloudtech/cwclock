package handlers

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http/httptest"
	"testing"

	"cwclock-api/internal/models"
)

// The OIDC token URL is optional: empty is accepted (the signed JWT is then the
// Bearer), an explicit empty value clears a stored one, an absent one keeps it.
func TestNormalizeOIDCOptionalTokenURL(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	h := &AIHandler{}
	base := models.AIConnection{Provider: models.AIFormatLiteLLMOIDC, BaseURL: "https://gateway.example.com", Model: "m"}
	empty := ""

	got, ok := h.normalizeOIDC(httptest.NewRecorder(), aiConnectionPayload{TokenURL: &empty, Credentials: keyPEM,
		ClientID: "c", KeyID: "k"}, nil, base)
	if !ok || got.OIDC == nil || got.OIDC.TokenURL != "" {
		t.Fatalf("empty token URL on create: %+v %v", got.OIDC, ok)
	}

	stored := base
	stored.Credentials = keyPEM
	stored.OIDC = &models.AIConnectionOIDC{TokenURL: "https://idp.example.com/token", ClientID: "c", KeyID: "k"}
	if got, ok = h.normalizeOIDC(httptest.NewRecorder(), aiConnectionPayload{}, &stored, base); !ok ||
		got.OIDC.TokenURL != "https://idp.example.com/token" {
		t.Fatalf("absent token URL must keep the stored one: %+v %v", got.OIDC, ok)
	}
	if got, ok = h.normalizeOIDC(httptest.NewRecorder(), aiConnectionPayload{TokenURL: &empty, ClientID: "c", KeyID: "k"},
		&stored, base); !ok || got.OIDC.TokenURL != "" {
		t.Fatalf("empty token URL must clear the stored one: %+v %v", got.OIDC, ok)
	}
	bad := "ftp://idp"
	if _, ok = h.normalizeOIDC(httptest.NewRecorder(), aiConnectionPayload{TokenURL: &bad, Credentials: keyPEM,
		ClientID: "c", KeyID: "k"}, nil, base); ok {
		t.Fatal("a non-http token URL accepted")
	}
}
