SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.prompts (
    id bigserial PRIMARY KEY,
    organization_id bigint NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    live_version integer NOT NULL,
    latest_version integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_prompts_versions CHECK (live_version >= 1 AND live_version <= latest_version)
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_prompts_organization_name ON {{SCHEMA}}.prompts (organization_id, name);

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.prompt_versions (
    prompt_id bigint NOT NULL REFERENCES {{SCHEMA}}.prompts (id) ON DELETE CASCADE,
    version integer NOT NULL,
    text text NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (prompt_id, version)
);
