#!/usr/bin/env bash
# Backs up JobTrace's database to BACKUP_DIR (default ~/jobtrace-backups, outside the repository
# so the data cannot end up in git or in an image) and deletes backups 8 days old or more.
# Runs every 3 days from cron on the Pi. If anything fails, a message goes to Discord, using
# DISCORD_WEBHOOK_URL from .env. Restoring is described in DEPLOY.md.
set -euo pipefail

cd "$(dirname "$0")/.."

backup_dir="${BACKUP_DIR:-$HOME/jobtrace-backups}"
partial=""

# One value from .env. Only the webhook is read; the database login stays in its container.
env_value() {
  [ -f .env ] || return 0
  sed -n "s/^$1=//p" .env | tail -n 1 | tr -d "\"'\r"
}

notify() {
  local url="${DISCORD_WEBHOOK_URL:-$(env_value DISCORD_WEBHOOK_URL)}"
  if [ -z "$url" ]; then
    echo "backup: DISCORD_WEBHOOK_URL is not set, so no message was sent" >&2
    return
  fi
  curl --fail --silent --show-error --max-time 10 --header 'Content-Type: application/json' \
    --data "{\"content\": \"$1\"}" "$url" > /dev/null ||
    echo "backup: could not send the Discord message" >&2
}

# Runs however the script ends.
finish() {
  local status=$?
  if [ -n "$partial" ]; then
    rm -f "$partial"
  fi
  if [ "$status" -ne 0 ]; then
    notify "JobTrace backup FAILED on $(hostname). Older backups were kept."
  fi
}
trap finish EXIT

# Readable by this user only.
umask 077
mkdir -p "$backup_dir"

file="$backup_dir/jobtrace-$(date +%Y-%m-%d_%H%M%S).dump"
partial="$file.partial"

# The single quotes are on purpose: the two variables are the Postgres container's own.
# shellcheck disable=SC2016
docker compose exec -T postgres sh -c \
  'pg_dump --format=custom --username="$POSTGRES_USER" "$POSTGRES_DB"' > "$partial"

# Read the whole file back: a backup that pg_restore cannot read is not a backup.
docker compose exec -T postgres pg_restore --file=/dev/null < "$partial"

mv "$partial" "$file"

# Only reached when the new backup is good, so a run of failures never removes the last one.
# By age, not by count, so the backups taken by several deploys cannot push out the older ones.
find "$backup_dir" -maxdepth 1 \( -name 'jobtrace-*.dump' -o -name 'jobtrace-*.partial' \) \
  -mtime +7 -delete

echo "backup: wrote $file"
