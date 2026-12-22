-- Development only: production never relies on a down-migration (R6).
SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.org_provider_credentials DROP COLUMN IF EXISTS upstream_headers;
ALTER TABLE {{SCHEMA}}.providers DROP COLUMN IF EXISTS upstream_headers;
