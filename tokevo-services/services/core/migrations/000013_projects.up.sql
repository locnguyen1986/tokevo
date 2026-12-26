SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.org_projects (
    id bigserial PRIMARY KEY,
    organization_id bigint NOT NULL,
    public_id text NOT NULL,
    name text NOT NULL,
    monthly_budget_usd numeric(14,2),
    archived_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_org_projects_budget CHECK (monthly_budget_usd > 0)
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_org_projects_public_id ON {{SCHEMA}}.org_projects (public_id);
CREATE UNIQUE INDEX IF NOT EXISTS uk_org_projects_active_name ON {{SCHEMA}}.org_projects (organization_id, lower(name)) WHERE archived_at IS NULL;

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.org_project_sources (
    organization_id bigint NOT NULL,
    kind text NOT NULL,
    value text NOT NULL,
    label text DEFAULT ''::text NOT NULL,
    project_id bigint NOT NULL REFERENCES {{SCHEMA}}.org_projects (id) ON DELETE CASCADE,
    PRIMARY KEY (organization_id, kind, value),
    CONSTRAINT ck_org_project_sources_kind CHECK (kind IN ('tag', 'api_key'))
);
CREATE INDEX IF NOT EXISTS ix_org_project_sources_project ON {{SCHEMA}}.org_project_sources (project_id);

ALTER TABLE {{SCHEMA}}.org_usage_report_settings ADD COLUMN IF NOT EXISTS email_weekly boolean DEFAULT false NOT NULL;

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.org_weekly_emails (
    organization_id bigint NOT NULL,
    week_start date NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    lease_until timestamp with time zone,
    sent_at timestamp with time zone,
    delivered text[] DEFAULT '{}'::text[] NOT NULL,
    error text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (organization_id, week_start),
    CONSTRAINT ck_org_weekly_emails_monday CHECK (EXTRACT(isodow FROM week_start) = 1)
);
CREATE INDEX IF NOT EXISTS ix_org_weekly_emails_unsent ON {{SCHEMA}}.org_weekly_emails (week_start) WHERE sent_at IS NULL;
