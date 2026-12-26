SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.refresh_tokens DROP CONSTRAINT IF EXISTS refresh_tokens_session_id_fkey;

CREATE INDEX IF NOT EXISTS idx_auth_refresh_tokens_session ON {{SCHEMA}}.refresh_tokens (session_id) WHERE revoked_at IS NULL;
