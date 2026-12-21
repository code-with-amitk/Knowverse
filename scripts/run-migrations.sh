#!/bin/sh
set -eu

: "${PGHOST:?PGHOST is required}"
: "${PGDATABASE:?PGDATABASE is required}"
: "${PGUSER:?PGUSER is required}"
: "${PGPASSWORD:?PGPASSWORD is required}"
: "${KNOWVERSE_APP_PASSWORD:?KNOWVERSE_APP_PASSWORD is required}"

psql -v ON_ERROR_STOP=1 -v app_password="$KNOWVERSE_APP_PASSWORD" <<'SQL'
SELECT format(
    'CREATE ROLE knowverse_app LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD %L',
    :'app_password')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'knowverse_app')
\gexec
ALTER ROLE knowverse_app LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD :'app_password';
SQL

psql -v ON_ERROR_STOP=1 <<'SQL'
CREATE TABLE IF NOT EXISTS knowverse_schema_migrations (
    version text PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
);
SQL

for migration in /migrations/*.up.sql; do
    [ -f "$migration" ] || continue

    filename=${migration##*/}
    version=${filename%%_*}
    case "$version" in
        ''|*[!0-9]*)
            echo "invalid migration filename: $filename" >&2
            exit 1
            ;;
    esac

    if [ "$(sed -n '1p' "$migration" | tr -d '\r')" != "BEGIN;" ] ||
        [ "$(tail -n 1 "$migration" | tr -d '\r')" != "COMMIT;" ]; then
        echo "migration must be wrapped in BEGIN/COMMIT: $filename" >&2
        exit 1
    fi

    applied=$(psql -Atq -v ON_ERROR_STOP=1 \
        -c "SELECT EXISTS (SELECT 1 FROM knowverse_schema_migrations WHERE version = '$version')")
    if [ "$applied" = "t" ]; then
        echo "Skipping applied migration $version"
        continue
    fi

    echo "Applying migration $version"
    {
        printf 'BEGIN;\n'
        sed '1d;$d' "$migration"
        printf "INSERT INTO knowverse_schema_migrations (version) VALUES ('%s');\n" "$version"
        printf 'COMMIT;\n'
    } | psql -v ON_ERROR_STOP=1
done
