SET LOCAL lock_timeout = '5s';

DROP TABLE IF EXISTS {{SCHEMA}}.org_weekly_emails;
ALTER TABLE {{SCHEMA}}.org_usage_report_settings DROP COLUMN IF EXISTS email_weekly;
DROP TABLE IF EXISTS {{SCHEMA}}.org_project_sources;
DROP TABLE IF EXISTS {{SCHEMA}}.org_projects;
