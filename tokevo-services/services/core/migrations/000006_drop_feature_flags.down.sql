SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.feature_flags (
    id uuid DEFAULT gen_random_uuid() PRIMARY KEY,
    key character varying(50) NOT NULL UNIQUE,
    name character varying(255) NOT NULL,
    description text,
    category character varying(50),
    metadata jsonb,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_feature_flags_category ON {{SCHEMA}}.feature_flags USING btree (category);
CREATE INDEX IF NOT EXISTS idx_feature_flags_key ON {{SCHEMA}}.feature_flags USING btree (key);
ALTER TABLE {{SCHEMA}}.model_catalogs
    ADD COLUMN IF NOT EXISTS requires_feature_flag character varying(50)
    REFERENCES {{SCHEMA}}.feature_flags (key) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_model_catalogs_requires_feature_flag ON {{SCHEMA}}.model_catalogs USING btree (requires_feature_flag);
