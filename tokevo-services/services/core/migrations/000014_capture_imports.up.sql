SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.capture_records ADD COLUMN IF NOT EXISTS source text DEFAULT 'tokevo'::text NOT NULL;
ALTER TABLE {{SCHEMA}}.capture_sessions ADD COLUMN IF NOT EXISTS source text DEFAULT 'tokevo'::text NOT NULL;

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.capture_imports (
    id text PRIMARY KEY,
    organization_id bigint NOT NULL,
    source text NOT NULL,
    base_url text NOT NULL,
    range_from timestamp with time zone NOT NULL,
    range_to timestamp with time zone NOT NULL,
    read_from timestamp with time zone NOT NULL,
    state text DEFAULT 'running'::text NOT NULL,
    imported integer DEFAULT 0 NOT NULL,
    already_stored integer DEFAULT 0 NOT NULL,
    content_too_large integer DEFAULT 0 NOT NULL,
    skipped_retention integer DEFAULT 0 NOT NULL,
    skipped_unreadable integer DEFAULT 0 NOT NULL,
    limit_reached boolean DEFAULT false NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    heartbeat_at timestamp with time zone DEFAULT now() NOT NULL,
    waiting_until timestamp with time zone,
    finished_at timestamp with time zone,
    CONSTRAINT ck_capture_imports_state CHECK (state IN ('running', 'done', 'failed', 'cancelled', 'interrupted'))
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_capture_imports_running ON {{SCHEMA}}.capture_imports (organization_id) WHERE state = 'running';
CREATE INDEX IF NOT EXISTS idx_capture_imports_org ON {{SCHEMA}}.capture_imports (organization_id, created_at DESC);
