SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.model_catalogs DROP COLUMN IF EXISTS requires_feature_flag;
DROP TABLE IF EXISTS {{SCHEMA}}.feature_flags;
