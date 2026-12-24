#!/usr/bin/env bash
# Save the whole database to one encrypted-at-rest-by-you file.
#   DATABASE_URL=postgres://... scripts/backup.sh [folder]   (default: ./backups)
# The file holds customers' names and phone numbers: keep it private, and
# never put it in git or a CI artifact. KEEP=14 is how many files stay.
# pg_dump must be as new as the server. If it isn't, use Docker:
#   PG_IMAGE=postgres:17-alpine DATABASE_URL=... scripts/backup.sh
set -euo pipefail # grep -c, not -q: -q stops reading early, which fails the pipe
: "${DATABASE_URL:?Set DATABASE_URL to the database to save}"
dir="${1:-backups}"
keep="${KEEP:-14}"
umask 077
mkdir -p "$dir"
file="$dir/booking-$(date -u +%Y%m%dT%H%M%SZ).dump"

run() {
  if [ -n "${PG_IMAGE:-}" ]; then
    docker run --rm -i --network host -e DATABASE_URL "$PG_IMAGE" sh -c "$1"
  else
    sh -c "$1"
  fi
}

# The URL is read from the environment, so its password never shows in `ps`
# on this side. Only our own schema: Supabase owns the others.
trap 'rm -f "$file.part"' EXIT
export DATABASE_URL
run 'pg_dump --format=custom --no-owner --no-privileges --schema=public --dbname="$DATABASE_URL"' > "$file.part"
run 'pg_restore --list' < "$file.part" | grep -c 'TABLE DATA public bookings' > /dev/null || { echo "The backup has no bookings table: not kept." >&2; exit 1; }
mv "$file.part" "$file"
echo "Saved $file ($(du -h "$file" | cut -f1))"

# Remove the oldest ones, only files this script names.
find "$dir" -maxdepth 1 -type f -name 'booking-*.dump' | sort -r | tail -n "+$((keep + 1))" | while read -r old; do
  rm -- "$old"
  echo "Removed old backup $old"
done
