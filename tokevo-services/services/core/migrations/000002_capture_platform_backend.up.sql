SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.capture_platform_backend (
    id smallint PRIMARY KEY DEFAULT 1,
    backend text NOT NULL,
    recorded_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_capture_platform_backend_single_row CHECK (id = 1),
    CONSTRAINT ck_capture_platform_backend_backend CHECK (backend = ANY (ARRAY['s3'::text, 'local'::text]))
);
