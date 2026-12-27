SET LOCAL lock_timeout = '5s';

DROP TABLE IF EXISTS {{SCHEMA}}.org_spend_alert_emails;
ALTER TABLE {{SCHEMA}}.org_usage_report_settings DROP COLUMN IF EXISTS email_unusual_days;
