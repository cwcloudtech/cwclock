# cwclock CLI

Command line interface to manage CWClock (records, timesheets, invoices, organizations...), with an
embedded MCP server and an AI agent. The full documentation is on
[cwcloud.tech](https://www.cwcloud.tech/docs/tutorials/cwclock/cli).

```shell
cd cwclock-cli
go build ./... && go vet ./... && go test ./...
```

## AI agent: troubleshooting a failed AI call

When the AI provider fails (the model or the OIDC token endpoint of `litellm-oidc-pkjwt` answered an
error, or it couldn't be reached: network error, timeout), the agent reports, besides its error:

* the provider's **HTTP code** (none on a network error), the **endpoint** called, the **step**
  (`model` or `token`) and the provider's **response body** (or the network error);
* the **request that failed**, as actually sent (method, full URL, every header, the JSON body with
  the conversation and the tools), ready to replay with `curl`.

Every secret is written `*******`: `Authorization` (keeping its scheme: `Bearer *******`),
`x-api-key`, `x-goog-api-key`, `X-Auth-Token`, `api-key`, `x-litellm-api-key`, every
`AI_PROVIDER_ADDITIONAL_HEADERS` value, a key in the query string (Gemini's `?key=`), secret-named
JSON fields of the body and of the tools payload (`api_key`, `token`, `access_token`, `password`,
`secret`, `authorization`...), `Bearer` values, the configured API key, the OIDC access token /
signed assertion wherever they show up, and the token form's `client_assertion`. Replace the
`*******` with your own values to replay the request.

### `cwclock ai agent`

On a provider failure, `cwclock ai agent -p ...` (and the interactive mode `-i`) prints to
**stderr**, after the error message, the HTTP code, the endpoint, the step, the response body
(pretty-printed when it's JSON) and the `curl` command:

```text
Error: failed to process prompt: OpenAI API error: {"error":{"message":"Rate limit reached"}}
--- AI provider troubleshooting ---
HTTP code: 429
Endpoint: https://api.openai.com/v1/chat/completions
Step: model
Response body:
{
  "error": {
    "message": "Rate limit reached"
  }
}
Request to reproduce (secrets are masked as *******):
curl -X POST 'https://api.openai.com/v1/chat/completions' \
  -H 'Authorization: Bearer *******' \
  -H 'Content-Type: application/json' \
  -H 'X-Tenant: *******' \
  --data-raw '{"model":"gpt-4o","messages":[...],"tools":[...]}'
```

### `cwclock ai web-agent`

The web agent speaks the CWCloud **external adapter** protocol. On a provider failure it answers
**HTTP 502** with the usual `status`, `message` and `usage` fields plus the troubleshooting details:

```json
{
  "status": "ko",
  "message": "OpenAI API error: {\"error\":{\"message\":\"Rate limit reached\"}}",
  "usage": {},
  "upstream": {
    "http_code": 429,
    "endpoint": "https://api.openai.com/v1/chat/completions",
    "step": "model",
    "body": "{\"error\":{\"message\":\"Rate limit reached\"}}"
  },
  "request": {
    "method": "POST",
    "url": "https://api.openai.com/v1/chat/completions",
    "headers": {"Authorization": "Bearer *******", "Content-Type": "application/json"},
    "body": "{\"model\":\"gpt-4o\",\"messages\":[...],\"tools\":[...]}"
  }
}
```

`upstream.http_code` is absent on a network error. When the OIDC token request failed,
`token_request` (`{method, url, headers, body, form}`, `client_assertion` masked) replaces
`request`. A failure that isn't the provider's keeps its previous answer (400 on a bad payload, 500
otherwise) without these fields.
