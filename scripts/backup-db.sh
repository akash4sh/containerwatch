#!/usr/bin/env bash
set -euo pipefail
if (( $# < 1 )); then
  echo 'Usage: backup-db.sh OUTPUT.dump [compose options]' >&2
  exit 2
fi
output=$1
shift
umask 077
if [[ -e "$output" || -L "$output" ]]; then
  echo 'Choose a new backup destination.' >&2
  exit 2
fi
temporary=$(mktemp -- "${output}.partial.XXXXXXXX")
trap 'rm -f -- "$temporary"' EXIT
if [[ -n ${CW_COMPOSE_COMMAND:-} ]]; then
  compose=("$CW_COMPOSE_COMMAND")
else
  compose=(docker compose)
fi
"${compose[@]}" -f compose.production.yaml "$@" exec -T db \
  pg_dump --format=custom --no-owner --no-privileges -U containerwatch -d containerwatch > "$temporary"
"${compose[@]}" -f compose.production.yaml "$@" exec -T db pg_restore --list < "$temporary" >/dev/null
# A hard link publishes the finished archive atomically and never overwrites.
ln -T -- "$temporary" "$output"
