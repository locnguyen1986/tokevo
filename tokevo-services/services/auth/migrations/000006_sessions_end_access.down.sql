SET LOCAL lock_timeout = '5s';

DROP INDEX IF EXISTS {{SCHEMA}}.idx_auth_refresh_tokens_session;

UPDATE {{SCHEMA}}.refresh_tokens SET session_id = NULL WHERE session_id IS NOT NULL;

ALTER TABLE {{SCHEMA}}.refresh_tokens
    ADD CONSTRAINT refresh_tokens_session_id_fkey FOREIGN KEY (session_id) REFERENCES {{SCHEMA}}.sessions(id) ON DELETE CASCADE;
