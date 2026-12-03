#!/usr/bin/env bash
# Apply supabase/migrations/*.sql that the database hasn't recorded yet.
#
# Uses the Supabase CLI's own history table (supabase_migrations.schema_migrations),
# so `supabase migration list` stays accurate. Each file runs in one transaction
# together with its history row: it either applies completely or not at all.
# Versions recorded in the database but missing here (e.g. from another branch)
# are left alone.
#
#   DATABASE_URL=… scripts/ci/apply-supabase-migrations.sh            apply
#   DATABASE_URL=… scripts/ci/apply-supabase-migrations.sh --dry-run  list what would run
set -euo pipefail
: "${DATABASE_URL:?DATABASE_URL is not set}"
DIR="${MIGRATIONS_DIR:-supabase/migrations}"
DRY=0; [ "${1:-}" = "--dry-run" ] && DRY=1
export PGOPTIONS="${PGOPTIONS:-} -c client_min_messages=warning"

psql_q() { psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -X -qAt "$@"; }

psql_q -c "create schema if not exists supabase_migrations;
           create table if not exists supabase_migrations.schema_migrations (version text primary key, statements text[], name text);" >/dev/null
applied="$(psql_q -c "select version from supabase_migrations.schema_migrations")"

pending=0
for f in "$DIR"/*.sql; do
  base="$(basename "$f" .sql)"; version="${base%%_*}"; name="${base#*_}"
  if grep -qxF "$version" <<<"$applied"; then
    echo "  recorded  $base"
    continue
  fi
  pending=$((pending + 1))
  if [ "$DRY" = 1 ]; then echo "  pending   $base"; continue; fi
  echo "  applying  $base"
  psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -X -q --single-transaction \
    -f "$f" \
    -c "insert into supabase_migrations.schema_migrations (version, name) values ('$version', '$name')"
done
echo "done: $pending migration(s) $([ "$DRY" = 1 ] && echo pending || echo applied)"
