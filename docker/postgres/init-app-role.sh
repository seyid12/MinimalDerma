#!/bin/sh
set -eu

# Creates the non-superuser application role ('salon_app') with the runtime
# password supplied via APP_DB_PASSWORD (never hardcoded in production).
APP_USER="${APP_DB_USER:-salon_app}"
APP_PASS="${APP_DB_PASSWORD:-}"

if [ -z "$APP_PASS" ]; then
  echo "ERROR: APP_DB_PASSWORD must be set before initializing PostgreSQL" >&2
  exit 1
fi

psql -v ON_ERROR_STOP=1 \
  --username "$POSTGRES_USER" \
  --dbname "$POSTGRES_DB" \
  -v app_user="$APP_USER" \
  -v app_pass="$APP_PASS" <<'EOSQL'
SELECT set_config('init.app_user', :'app_user', false);
SELECT set_config('init.app_pass', :'app_pass', false);

DO $$
DECLARE
    v_user TEXT := current_setting('init.app_user');
    v_pass TEXT := current_setting('init.app_pass');
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = v_user) THEN
        EXECUTE format(
            'CREATE ROLE %I LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS',
            v_user, v_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS',
            v_user, v_pass
        );
    END IF;
END
$$;
EOSQL
