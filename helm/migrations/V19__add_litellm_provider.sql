-- LiteLLM as an AI provider (global/ai-instruct-4): the same gateway as
-- litellm-oidc-pkjwt (OpenAI or Anthropic standard, same URL building) without
-- the OIDC authentication. A new wire `format` ("litellm") handled in
-- internal/ai; the connection's standard (openai | anthropic) lives in
-- ai_connections.data.litellm, its optional API key in the token (sent as
-- Bearer, never returned by the API).
--
-- No default address nor model: both are the gateway's own, so the form asks for them.
-- "LiteLLM" sits right before "LiteLLM + OIDC + PKJWT" in the provider select
-- (ORDER BY position, name): it takes position 8, the OIDC one moves to 9.
UPDATE ai_providers SET position = 9, updated_at = now() WHERE name = 'litellm-oidc-pkjwt';

INSERT INTO ai_providers (name, format, base_url, default_model, position, data) VALUES
    ('litellm', 'litellm', '', '', 8, jsonb_build_object(
        'label', 'LiteLLM',
        'keyHint', '',
        'models', jsonb_build_array()
    ))
ON CONFLICT (name) DO NOTHING;
