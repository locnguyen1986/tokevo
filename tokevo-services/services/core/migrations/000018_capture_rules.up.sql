SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.org_capture_settings
    ADD COLUMN IF NOT EXISTS rules jsonb DEFAULT '{}'::jsonb NOT NULL,
    ADD COLUMN IF NOT EXISTS storage_limit_bytes bigint DEFAULT 0 NOT NULL,
    ADD COLUMN IF NOT EXISTS storage_used_bytes bigint DEFAULT 0 NOT NULL,
    ADD COLUMN IF NOT EXISTS storage_measured_at timestamp with time zone;

ALTER TABLE {{SCHEMA}}.capture_blocks ADD COLUMN IF NOT EXISTS stored_bytes integer;

ALTER TABLE {{SCHEMA}}.org_langfuse_syncs ADD COLUMN IF NOT EXISTS scope jsonb DEFAULT '{}'::jsonb NOT NULL;
UPDATE {{SCHEMA}}.org_langfuse_syncs SET scope = jsonb_build_object('tags', to_jsonb(tags)) WHERE tags <> '{}';
ALTER TABLE {{SCHEMA}}.org_langfuse_syncs DROP COLUMN IF EXISTS tags;

CREATE INDEX IF NOT EXISTS idx_capture_records_storage ON {{SCHEMA}}.capture_records (organization_id, storage_provider) INCLUDE (stored_bytes);
