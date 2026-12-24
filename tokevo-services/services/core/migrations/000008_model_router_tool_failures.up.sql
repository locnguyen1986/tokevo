SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.model_router_policies
    ADD COLUMN IF NOT EXISTS escalate_on_tool_failures jsonb,
    ADD CONSTRAINT ck_model_router_policies_tool_failures
        CHECK (((escalate_on_tool_failures IS NULL) OR (jsonb_typeof(escalate_on_tool_failures) = 'object'::text)));
