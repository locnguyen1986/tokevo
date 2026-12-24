SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.model_router_policies
    ADD COLUMN IF NOT EXISTS rules jsonb DEFAULT '[]'::jsonb NOT NULL,
    ADD CONSTRAINT ck_model_router_policies_rules CHECK ((jsonb_typeof(rules) = 'array'::text));
