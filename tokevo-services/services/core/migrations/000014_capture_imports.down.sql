SET LOCAL lock_timeout = '5s';

DROP TABLE IF EXISTS {{SCHEMA}}.capture_imports;
ALTER TABLE {{SCHEMA}}.capture_sessions DROP COLUMN IF EXISTS source;
ALTER TABLE {{SCHEMA}}.capture_records DROP COLUMN IF EXISTS source;
