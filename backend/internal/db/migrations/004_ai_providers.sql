-- Migrate legacy single OpenAI-compatible API key into the structured AI provider key namespace.
INSERT OR IGNORE INTO system_settings (key, value, updated_at)
SELECT 'ai_api_key_openai_compat', value, updated_at
FROM system_settings
WHERE key = 'llm_api_key' AND value <> '';
