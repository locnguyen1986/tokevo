SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.virtual_models
    ADD COLUMN IF NOT EXISTS judge character varying(255) NOT NULL DEFAULT '';
