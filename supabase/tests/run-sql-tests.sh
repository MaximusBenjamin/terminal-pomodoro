#!/usr/bin/env bash
# Runs the SQL tests in a throwaway Postgres container: applies a stub of
# Supabase's auth schema and roles, every migration in order, then each
# *_test.sql here. Needs Docker; touches no Supabase project.
#
#   supabase/tests/run-sql-tests.sh
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
migrations="$here/../migrations"
image="${PG_IMAGE:-postgres:17-alpine}"
name="tpom-sqltest-$$"

# The files are mounted for the test that applies a migration again (\i).
docker run -d --rm --name "$name" -e POSTGRES_PASSWORD=test -v "$here/..:/supabase:ro" \
  "$image" -c wal_level=logical >/dev/null
trap 'docker rm -f -v "$name" >/dev/null 2>&1 || true' EXIT

for _ in $(seq 1 60); do
  docker exec "$name" pg_isready -U postgres -q 2>/dev/null && break
  sleep 0.5
done
# pg_isready can report ready during the image's init restart.
sleep 1
until docker exec "$name" psql -U postgres -qc 'select 1' >/dev/null 2>&1; do sleep 0.5; done

run() { docker exec -i "$name" psql -U postgres -q -v ON_ERROR_STOP=1 -X "$@"; }

run < "$here/supabase_stub.sql"
for f in "$migrations"/*.sql; do
  run < "$f" >/dev/null || { echo "migration failed: $(basename "$f")" >&2; exit 1; }
done

status=0
for t in "$here"/*_test.sql; do
  if run < "$t"; then
    echo "ok   $(basename "$t")"
  else
    echo "FAIL $(basename "$t")" >&2
    status=1
  fi
done
exit $status
