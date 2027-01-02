SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.org_langfuse_syncs (
    organization_id bigint PRIMARY KEY,
    base_url text NOT NULL,
    public_key text DEFAULT ''::text NOT NULL,
    project_id text DEFAULT ''::text NOT NULL,
    langfuse_project text DEFAULT ''::text NOT NULL,
    project_name text DEFAULT ''::text NOT NULL,
    secret_ciphertext text NOT NULL,
    key_id text NOT NULL,
    content text DEFAULT 'full'::text NOT NULL,
    people text DEFAULT 'names'::text NOT NULL,
    tags text[] DEFAULT '{}'::text[] NOT NULL,
    state text DEFAULT 'on'::text NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    failures integer DEFAULT 0 NOT NULL,
    retry_at timestamp with time zone,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_org_langfuse_syncs_content CHECK (content IN ('full', 'figures')),
    CONSTRAINT ck_org_langfuse_syncs_people CHECK (people IN ('names', 'codes')),
    CONSTRAINT ck_org_langfuse_syncs_state CHECK (state IN ('on', 'paused'))
);

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.langfuse_sync_records (
    execution_id text PRIMARY KEY REFERENCES {{SCHEMA}}.capture_records (execution_id) ON DELETE CASCADE,
    organization_id bigint NOT NULL REFERENCES {{SCHEMA}}.org_langfuse_syncs (organization_id) ON DELETE CASCADE,
    state text DEFAULT 'waiting'::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    next_attempt_at timestamp with time zone DEFAULT now() NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    queued_at timestamp with time zone DEFAULT now() NOT NULL,
    sent_at timestamp with time zone,
    CONSTRAINT ck_langfuse_sync_records_state CHECK (state IN ('waiting', 'sent', 'failed'))
);
CREATE INDEX IF NOT EXISTS idx_langfuse_sync_records_waiting ON {{SCHEMA}}.langfuse_sync_records (organization_id, next_attempt_at) WHERE state = 'waiting';
CREATE INDEX IF NOT EXISTS idx_langfuse_sync_records_org ON {{SCHEMA}}.langfuse_sync_records (organization_id, state, sent_at);
