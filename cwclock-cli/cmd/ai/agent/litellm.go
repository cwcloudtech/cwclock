package agent

// litellm (global/ai-instruct-4): the same AI gateway as litellm-oidc-pkjwt,
// the same OpenAI / Anthropic standard and URL building (/v1 appended once),
// without the OIDC authentication. Configured with litellm_{standard,base_url,
// api_key,model} (env CWCLOCK_LITELLM_*). The API key is optional: when set it
// is sent as "Authorization: Bearer <key>" for both standards, when empty no
// Authorization header is sent; AI_PROVIDER_ADDITIONAL_HEADERS carries any
// other authentication the gateway needs. The key is never printed.

import (
	"fmt"
	"net/http"
	"strings"

	"cwclock/utils"
)

const providerLiteLLM = "litellm"

// liteLLMStandard normalizes litellm_standard: openai when blank, openai or
// anthropic, anything else refused.
func liteLLMStandard(raw string) (string, error) {
	standard := strings.ToLower(strings.TrimSpace(raw))
	switch standard {
	case utils.EMPTY:
		return oidcStandardOpenAI, nil
	case oidcStandardOpenAI, oidcStandardAnthropic:
		return standard, nil
	}
	return utils.EMPTY, fmt.Errorf("litellm_standard must be %s or %s, got %q",
		oidcStandardOpenAI, oidcStandardAnthropic, raw)
}

// liteLLMAuth sets the Bearer when a key is configured, nothing otherwise.
func (agent *LLMAgent) liteLLMAuth(req *http.Request) {
	if utils.IsNotBlank(agent.apiKey) {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(agent.apiKey))
	}
}

// maskSecrets hides the API key and the extra header values in a provider's
// answer before it travels into an error.
func (agent *LLMAgent) maskSecrets(text string) string {
	secrets := []string{agent.apiKey}
	for _, header := range agent.extraHeaders {
		secrets = append(secrets, header.value)
	}
	for _, secret := range secrets {
		if len(strings.TrimSpace(secret)) < 4 {
			continue
		}
		text = strings.ReplaceAll(text, strings.TrimSpace(secret), "***")
	}
	return text
}
