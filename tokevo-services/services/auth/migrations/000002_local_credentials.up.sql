SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.local_credentials (
    user_id bigint PRIMARY KEY REFERENCES {{SCHEMA}}.users (id) ON DELETE CASCADE,
    password_hash text NOT NULL,
    failed_attempts integer DEFAULT 0 NOT NULL,
    locked_until timestamp with time zone,
    password_changed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_local_credentials_hash CHECK (password_hash LIKE '$argon2id$%'),
    CONSTRAINT ck_local_credentials_failed_attempts CHECK (failed_attempts >= 0)
);

COMMENT ON TABLE {{SCHEMA}}.local_credentials IS 'Tokevo-verified passwords (TOKEVO_AUTH_PASSWORD_DIRECTORY=local, Tokevo Lite). argon2id PHC strings only; never written when Keycloak is the directory.';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.local_bootstrap (
    id smallint PRIMARY KEY CHECK (id = 1),
    email text NOT NULL,
    user_id bigint NOT NULL,
    credential_fingerprint text NOT NULL,
    state text NOT NULL CHECK (state IN ('pending', 'complete')),
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT ck_local_bootstrap_completed CHECK ((state = 'complete') = (completed_at IS NOT NULL))
);

COMMENT ON TABLE {{SCHEMA}}.local_bootstrap IS 'State of the Tokevo Lite first-administrator bootstrap (auth-local-user bootstrap-admin). At most one row: pending (bound to user_id and the provisioned credential fingerprint, resumable only for that address) or complete (bootstrap is a permanent no-op).';

CREATE TABLE IF NOT EXISTS {{SCHEMA}}.local_install (
    id smallint PRIMARY KEY CHECK (id = 1),
    keyring_fingerprint text NOT NULL,
    claimed_at timestamp with time zone DEFAULT now() NOT NULL
);

COMMENT ON TABLE {{SCHEMA}}.local_install IS 'Tokevo Lite installation claim: the keyring fingerprint of the launcher that first initialized this database. At most one row, never overwritten.';
