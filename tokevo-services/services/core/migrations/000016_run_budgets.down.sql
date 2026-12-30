SET LOCAL lock_timeout = '5s';

DROP INDEX IF EXISTS {{SCHEMA}}.ix_workload_runs_org_started;
ALTER TABLE {{SCHEMA}}.workload_runs DROP COLUMN IF EXISTS budget_usd;
