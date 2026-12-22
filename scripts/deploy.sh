#!/usr/bin/env bash
# Deploys a published JobTrace version on the Pi.
#
#   scripts/deploy.sh             the newest commit on main
#   scripts/deploy.sh <commit>    that commit: to go back, or to deploy it again
#
# It downloads the image, backs up the database, checks out the commit so the config files match
# the image, starts it and waits until it is healthy. It never goes back by itself.
set -euo pipefail

backup_dir="${BACKUP_DIR:-$HOME/jobtrace-backups}"
history="$backup_dir/deployments.log"

say() { echo "deploy: $*"; }
fail() {
  echo "deploy: $*" >&2
  exit 1
}

env_value() {
  sed -n "s/^$1=//p" .env | tail -n 1 | tr -d "\"'\r"
}

# Saved in .env so that a later "docker compose up" by hand starts the same version.
set_version() {
  if grep -q '^JOBTRACE_VERSION=' .env; then
    sed -i "s/^JOBTRACE_VERSION=.*/JOBTRACE_VERSION=$1/" .env
  else
    printf '\nJOBTRACE_VERSION=%s\n' "$1" >> .env
  fi
}

# The newest version that started properly, other than the one given.
last_good_before() {
  [ -f "$history" ] || return 0
  awk -v skip="$1" '$3 == "ok" && $4 != skip { found = $4 } END { print found }' "$history"
}

record() {
  echo "$(date '+%Y-%m-%d %H:%M:%S') $1 $2" >> "$history"
}

# Everything is inside functions so that bash has read the whole script before the checkout below
# replaces this file.
main() {
  local wanted version current back healthy pair

  cd "$(dirname "$0")/.."

  # Nothing is changed until all of these pass.
  [ -f .env ] || fail "there is no .env here. Copy .env.example and fill it in."
  [ -n "${COMPOSE_FILE:-$(env_value COMPOSE_FILE)}" ] ||
    fail "add COMPOSE_FILE=docker-compose.yml to .env, or this would also start Prometheus and Grafana."
  [ -z "$(git status --porcelain --untracked-files=no)" ] ||
    fail "files here have been edited (see git status), and a checkout could lose the edits."
  git fetch --quiet origin || fail "could not reach GitHub. Nothing was changed."

  wanted="${1:-origin/main}"
  version="$(git rev-parse --verify --quiet "$wanted^{commit}")" || fail "there is no commit $wanted here."
  git cat-file -e "$version:scripts/deploy.sh" 2> /dev/null ||
    fail "$wanted is from before this script existed, so it cannot be deployed with it."
  current="$(git rev-parse HEAD)"

  say "downloading $version"
  JOBTRACE_VERSION="$version" docker compose pull --quiet app ||
    fail "there is no image for this commit. CI may still be running or have failed, and only the last
commit of each push gets an image. Nothing was changed."

  say "backing up the database"
  docker compose up --detach --wait --wait-timeout 120 postgres
  bash scripts/backup.sh || fail "the backup failed, so nothing was deployed."

  say "starting $version"
  git checkout --quiet --detach "$version"
  export JOBTRACE_VERSION="$version"
  set_version "$version"
  healthy=yes
  docker compose up --detach --no-build --wait --wait-timeout 120 || healthy=no

  # Compose does not notice that a mounted config file has new contents.
  for pair in loki:observability/loki-config.yaml tempo:observability/tempo.yaml \
    alloy:observability/alloy-config.alloy; do
    if ! git diff --quiet "$current" "$version" -- "${pair#*:}"; then
      say "restarting ${pair%%:*}, whose config changed"
      docker compose restart "${pair%%:*}"
    fi
  done

  back="$(last_good_before "$version")"
  if [ "$healthy" = no ]; then
    record failed "$version"
    docker compose logs --tail 30 app
    fail "$version did not become healthy. Its log is above.
${back:+To go back to the last version that worked: scripts/deploy.sh $back}"
  fi

  record ok "$version"
  say "running $version"
  if [ -n "$back" ]; then
    say "to go back to the version before: scripts/deploy.sh $back"
  fi
}

main "$@"
exit
