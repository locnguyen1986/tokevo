SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.connected_computers (
    id bigserial PRIMARY KEY,
    public_id text NOT NULL,
    organization_id bigint NOT NULL,
    user_id bigint NOT NULL,
    name text NOT NULL,
    secret_hash text NOT NULL,
    models jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_connected_computers_models CHECK ((jsonb_typeof(models) = 'array'::text))
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_connected_computers_public_id ON {{SCHEMA}}.connected_computers (public_id);
CREATE UNIQUE INDEX IF NOT EXISTS uk_connected_computers_owner_name ON {{SCHEMA}}.connected_computers (organization_id, user_id, name);
