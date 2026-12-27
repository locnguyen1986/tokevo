SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.org_usage_report_settings ADD COLUMN IF NOT EXISTS email_unusual_days boolean DEFAULT false NOT NULL;

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.org_spend_alert_emails (
    organization_id bigint NOT NULL,
    day date NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    lease_until timestamp with time zone,
    sent_at timestamp with time zone,
    delivered text[] DEFAULT '{}'::text[] NOT NULL,
    error text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (organization_id, day)
);
CREATE INDEX IF NOT EXISTS ix_org_spend_alert_emails_unsent ON {{SCHEMA}}.org_spend_alert_emails (day) WHERE sent_at IS NULL;
