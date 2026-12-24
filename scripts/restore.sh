#!/usr/bin/env bash
# Put a backup into an EMPTY database, then check it.
#   RESTORE_URL=postgres://... scripts/restore.sh backups/booking-....dump
# It refuses a database that already has tables, so it can't overwrite one.
set -euo pipefail # grep -c, not -q: -q stops reading early, which fails the pipe
: "${RESTORE_URL:?Set RESTORE_URL to a new, empty database}"
file="${1:?Which backup file?}"
[ -s "$file" ] || { echo "No such file: $file" >&2; exit 1; }

run() {
  if [ -n "${PG_IMAGE:-}" ]; then
    docker run --rm -i --network host -e RESTORE_URL "$PG_IMAGE" sh -c "$1"
  else
    sh -c "$1"
  fi
}
export RESTORE_URL

tables=$(run "psql -XAt \"\$RESTORE_URL\" -c \"SELECT count(*) FROM pg_tables WHERE schemaname = 'public'\"" < /dev/null)
if [ "$tables" != 0 ]; then
  echo "That database already has $tables tables. Restore into an empty one." >&2
  exit 1
fi
# Single-schema backups leave extensions out. Supabase may keep this one in a
# schema called "extensions", and the backup refers to it there.
where=public
if run 'pg_restore --schema-only --file=-' < "$file" | grep -c 'extensions\.gist_' > /dev/null; then where=extensions; fi
run "psql -Xq -v ON_ERROR_STOP=1 \"\$RESTORE_URL\" -c 'CREATE SCHEMA IF NOT EXISTS $where' -c 'CREATE EXTENSION IF NOT EXISTS btree_gist SCHEMA $where'" < /dev/null
# All or nothing.
run 'pg_restore --exit-on-error --single-transaction --no-owner --no-privileges --schema=public --dbname="$RESTORE_URL"' < "$file"
echo "Restored. Now check it: DATABASE_URL=<that database> go run ./cmd/app check"
