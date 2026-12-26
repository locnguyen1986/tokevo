SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.second_factors (
    user_id bigint PRIMARY KEY REFERENCES {{SCHEMA}}.users (id) ON DELETE CASCADE,
    secret text NOT NULL,
    last_step bigint NOT NULL DEFAULT 0,
    confirmed_at timestamp with time zone,
    created_at timestamp with time zone NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.second_factor_recovery_codes (
    user_id bigint NOT NULL REFERENCES {{SCHEMA}}.second_factors (user_id) ON DELETE CASCADE,
    code_hash text NOT NULL,
    used_at timestamp with time zone,
    PRIMARY KEY (user_id, code_hash)
);

ALTER TABLE {{SCHEMA}}.signin_settings DROP CONSTRAINT IF EXISTS signin_settings_key_check;
ALTER TABLE {{SCHEMA}}.signin_settings ADD CONSTRAINT signin_settings_key_check
    CHECK (key IN ('password', 'email_code', 'self_signup', 'admin_second_factor'));
