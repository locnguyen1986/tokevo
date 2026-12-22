-- 000004: virtual models (ADR-0005).
--
-- A virtual model is a platform-wide id (for example acme/high) that
-- names an ordered chain of catalog models. A Messages request naming it is
-- served by the first candidate that accepts it, falling back down the chain
-- while nothing has reached the client yet. Candidates are catalog
-- model_public_id values; fallback_on is the list of upstream statuses that
-- abandon a candidate; max_attempts bounds the candidates one request tries.
--
-- Locks (R6): the table is new and nothing references it; the bound only
-- keeps a boot from waiting should anything hold a schema lock. Every
-- statement is idempotent, so a failed boot simply reruns it.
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
