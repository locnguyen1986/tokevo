SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.model_router_policies DROP COLUMN IF EXISTS escalate_on_tool_failures;
