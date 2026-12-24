SET LOCAL lock_timeout = '5s';

DELETE FROM {{SCHEMA}}.virtual_models WHERE judge <> '';
ALTER TABLE {{SCHEMA}}.virtual_models DROP COLUMN IF EXISTS judge;
