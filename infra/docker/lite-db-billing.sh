#!/bin/sh
# Gives Tokevo Lite's database the billing service's login role and schema:
#
#   billing  LITE_BILLING_DB_USER  owns tokevo_billing
#
# scripts/billing.sh runs it in the lite-db container, as the superuser. Safe
# to repeat: it creates what is missing and sets the password it is given.
# Values arrive through psql variables, as in lite-db-init.sh.
set -eu

: "${LITE_BILLING_DB_USER:?LITE_BILLING_DB_USER is required}"
: "${LITE_BILLING_DB_PASSWORD:?LITE_BILLING_DB_PASSWORD is required}"
: "${LITE_APP_DB:?LITE_APP_DB is required}"

PGPASSWORD="$POSTGRES_PASSWORD" psql -q -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$LITE_APP_DB" \
	-v billing_user="$LITE_BILLING_DB_USER" -v billing_password="$LITE_BILLING_DB_PASSWORD" -v app_db="$LITE_APP_DB" <<'SQL'
SELECT format('CREATE ROLE %I', :'billing_user')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'billing_user')
\gexec
ALTER ROLE :"billing_user" LOGIN PASSWORD :'billing_password'
	NOSUPERUSER NOCREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS;
-- CREATE lets the billing service create its schema if it is missing and add
-- the trusted btree_gist extension its migrations need.
GRANT CONNECT, TEMPORARY, CREATE ON DATABASE :"app_db" TO :"billing_user";
CREATE SCHEMA IF NOT EXISTS tokevo_billing AUTHORIZATION :"billing_user";
REVOKE ALL ON SCHEMA tokevo_billing FROM PUBLIC;
SQL
