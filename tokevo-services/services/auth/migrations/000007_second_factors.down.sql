SET LOCAL lock_timeout = '5s';

DELETE FROM {{SCHEMA}}.signin_settings WHERE key = 'admin_second_factor';
ALTER TABLE {{SCHEMA}}.signin_settings DROP CONSTRAINT IF EXISTS signin_settings_key_check;
ALTER TABLE {{SCHEMA}}.signin_settings ADD CONSTRAINT signin_settings_key_check
    CHECK (key IN ('password', 'email_code', 'self_signup'));

DROP TABLE IF EXISTS {{SCHEMA}}.second_factor_recovery_codes;
DROP TABLE IF EXISTS {{SCHEMA}}.second_factors;
