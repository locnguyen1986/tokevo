SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.eval_runs (
    id bigserial PRIMARY KEY,
    public_id text NOT NULL,
    name text NOT NULL,
    set_digest text NOT NULL,
    policy_version integer,
    judge_model text DEFAULT ''::text NOT NULL,
    judge_cost_usd numeric(20,10),
    case_count integer NOT NULL,
    candidates jsonb NOT NULL,
    results jsonb NOT NULL,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_eval_runs_candidates CHECK ((jsonb_typeof(candidates) = 'array'::text)),
    CONSTRAINT ck_eval_runs_results CHECK ((jsonb_typeof(results) = 'array'::text))
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_eval_runs_public_id ON {{SCHEMA}}.eval_runs (public_id);
CREATE INDEX IF NOT EXISTS idx_eval_runs_created_at ON {{SCHEMA}}.eval_runs (created_at DESC, id DESC);
