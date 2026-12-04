-- LiteLLM + OIDC + PKJWT as an AI provider: an AI gateway (typically LiteLLM,
-- which exposes both the OpenAI and the Anthropic APIs) behind an OIDC
-- authorization server. The gateway takes a Bearer access token obtained with
-- the client credentials grant, the client authenticated by a JWT assertion
-- signed with its private key (private_key_jwt, RFC 7523).
--
-- A new wire `format` ("litellm-oidc-pkjwt") handled in internal/ai; the
-- connection's own settings (standard openai|anthropic, token URL, client ID,
-- key ID, scopes) live in ai_connections.data.oidc, and its two secrets
-- (credentials: a credentials JSON or a PKCS#12 bundle in base64, auto-detected;
-- the P12 password) beside the token, never returned by the API.
--
-- No default address nor model: both are the gateway's own, so the form asks for them.
INSERT INTO ai_providers (name, format, base_url, default_model, position, data) VALUES
    ('litellm-oidc-pkjwt', 'litellm-oidc-pkjwt', '', '', 8, jsonb_build_object(
        'label', 'LiteLLM + OIDC + PKJWT',
        'keyHint', '',
        'models', jsonb_build_array()
    ));
