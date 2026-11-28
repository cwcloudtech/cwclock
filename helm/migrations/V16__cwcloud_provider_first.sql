-- CWCloud (CWAI) leads the AI provider catalogue: the providers list is served
-- ORDER BY position, name (store.ListAIProviders) and the others start at 1, so
-- position 0 puts cwcloud first in the "add a subscription" provider select
-- without renumbering anything else. Ids, formats and defaults are unchanged.
UPDATE ai_providers SET position = 0, updated_at = now() WHERE name = 'cwcloud';
