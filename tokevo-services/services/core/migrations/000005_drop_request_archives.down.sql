-- Development only: production never relies on a down-migration (R6).
SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.request_archives (
    id bigserial PRIMARY KEY,
    request_id varchar(64) NOT NULL,
    user_id varchar(255) NOT NULL,
    conversation_id varchar(255),
    chat_project_id varchar(255),
    model varchar(255) NOT NULL,
    provider varchar(255) NOT NULL,
    prompt_tokens integer NOT NULL DEFAULT 0,
    completion_tokens integer NOT NULL DEFAULT 0,
    total_tokens integer NOT NULL DEFAULT 0,
    request_type varchar(20) NOT NULL DEFAULT 'chat',
    s3_bucket varchar(255) NOT NULL,
    s3_key varchar(1024) NOT NULL,
    payload_size_bytes bigint NOT NULL DEFAULT 0,
    compressed_size_bytes bigint NOT NULL DEFAULT 0,
    archived_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_request_archives_conversation ON {{SCHEMA}}.request_archives (conversation_id) WHERE conversation_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_request_archives_created_at ON {{SCHEMA}}.request_archives (created_at);
CREATE INDEX IF NOT EXISTS idx_request_archives_request_id ON {{SCHEMA}}.request_archives (request_id);
CREATE INDEX IF NOT EXISTS idx_request_archives_user_id ON {{SCHEMA}}.request_archives (user_id);
CREATE UNIQUE INDEX IF NOT EXISTS uk_request_archives_s3_key ON {{SCHEMA}}.request_archives (s3_bucket, s3_key);
