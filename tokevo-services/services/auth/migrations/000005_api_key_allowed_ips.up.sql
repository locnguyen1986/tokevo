SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.api_keys ADD COLUMN IF NOT EXISTS allowed_ips text[] NOT NULL DEFAULT '{}';
