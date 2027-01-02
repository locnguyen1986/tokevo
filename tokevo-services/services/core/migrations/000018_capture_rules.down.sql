SET LOCAL lock_timeout = '5s';

DROP INDEX IF EXISTS {{SCHEMA}}.idx_capture_records_storage;
ALTER TABLE {{SCHEMA}}.capture_blocks DROP COLUMN IF EXISTS stored_bytes;
ALTER TABLE {{SCHEMA}}.org_langfuse_syncs ADD COLUMN IF NOT EXISTS tags text[] DEFAULT '{}'::text[] NOT NULL;
UPDATE {{SCHEMA}}.org_langfuse_syncs SET tags = ARRAY(SELECT jsonb_array_elements_text(scope->'tags')) WHERE jsonb_typeof(scope->'tags') = 'array';
ALTER TABLE {{SCHEMA}}.org_langfuse_syncs DROP COLUMN IF EXISTS scope;
ALTER TABLE {{SCHEMA}}.org_capture_settings
    DROP COLUMN IF EXISTS rules,
    DROP COLUMN IF EXISTS storage_limit_bytes,
    DROP COLUMN IF EXISTS storage_used_bytes,
    DROP COLUMN IF EXISTS storage_measured_at;
