package agent

import "testing"

func TestNormalizeProviderName(t *testing.T) {
	for in, want := range map[string]string{
		"litellm-oidc-pkjwt":   "litellm-oidc-pkjwt",
		"litellm_oidc_pkjwt":   "litellm-oidc-pkjwt",
		" LiteLLM_OIDC_PKJWT ": "litellm-oidc-pkjwt",
		"Mistral":              "mistral",
	} {
		if got := normalizeProviderName(in); got != want {
			t.Errorf("normalizeProviderName(%q) = %q, want %q", in, got, want)
		}
	}
}
