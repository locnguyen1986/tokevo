SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.providers
    ADD COLUMN IF NOT EXISTS upstream_headers jsonb;

ALTER TABLE {{SCHEMA}}.org_provider_credentials
    ADD COLUMN IF NOT EXISTS upstream_headers jsonb;
