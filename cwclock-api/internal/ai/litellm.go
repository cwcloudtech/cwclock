package ai

// litellm (global/ai-instruct-4): the same AI gateway as litellm-oidc-pkjwt,
// the same OpenAI / Anthropic standard choice and URL building, without the
// OIDC authentication. The API key is optional: when set it is sent as
// "Authorization: Bearer <key>" for both standards (what a LiteLLM proxy
// expects); when empty no Authorization header is sent at all, the extra
// headers carrying whatever authentication the gateway needs.

import (
	"context"
	"strings"

	"cwclock-api/internal/models"
)

// LiteLLMHeaders are the headers a litellm connection authenticates with.
func LiteLLMHeaders(connection models.AIConnection) map[string]string {
	headers := map[string]string{}
	if key := strings.TrimSpace(connection.Token); key != "" {
		headers["Authorization"] = "Bearer " + key
	}
	if connection.LiteLLMStandard() == models.AIStandardAnthropic {
		headers["anthropic-version"] = "2023-06-01"
	}
	return headers
}

// askLiteLLM asks the gateway in the connection's standard, at the URL built
// like litellm-oidc-pkjwt's (/v1 appended once).
func (c *Client) askLiteLLM(ctx context.Context, connection models.AIConnection,
	model string, request Request) (Response, error) {
	gateway := connection
	gateway.BaseURL = oidcBaseURL(connection.BaseURL)
	headers := LiteLLMHeaders(connection)
	if connection.LiteLLMStandard() == models.AIStandardAnthropic {
		return c.askAnthropic(ctx, gateway, model, request, headers)
	}
	return c.askOpenAI(ctx, gateway, model, request, headers)
}
