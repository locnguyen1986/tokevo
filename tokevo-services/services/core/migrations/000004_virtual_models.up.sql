SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.virtual_models (
    id bigserial PRIMARY KEY,
    public_id character varying(128) NOT NULL,
    display_name character varying(160) NOT NULL DEFAULT '',
    description character varying(1000) NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT true,
    candidates jsonb NOT NULL,
    fallback_on jsonb NOT NULL,
    max_attempts integer NOT NULL,
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    updated_at timestamp with time zone NOT NULL DEFAULT now(),
    CONSTRAINT virtual_models_max_attempts_chk CHECK (max_attempts BETWEEN 1 AND 8),
    CONSTRAINT virtual_models_candidates_array_chk CHECK (jsonb_typeof(candidates) = 'array'),
    CONSTRAINT virtual_models_fallback_on_array_chk CHECK (jsonb_typeof(fallback_on) = 'array')
);

CREATE UNIQUE INDEX IF NOT EXISTS virtual_models_public_id_unique
    ON {{SCHEMA}}.virtual_models (public_id);
