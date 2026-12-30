SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.workload_runs ADD COLUMN IF NOT EXISTS budget_usd numeric(20,6) CHECK (budget_usd > 0);
CREATE INDEX IF NOT EXISTS ix_workload_runs_org_started ON {{SCHEMA}}.workload_runs (organization_id, started_at DESC);
