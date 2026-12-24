SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.api_keys DROP COLUMN IF EXISTS allowed_ips;
