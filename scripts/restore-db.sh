#!/usr/bin/env bash
set -euo pipefail
if (( $# < 1 )); then
  echo 'Usage: restore-db.sh INPUT.dump [compose options]' >&2
  exit 2
fi
input=$1
shift
[[ -f "$input" && -r "$input" ]] || { echo 'Provide a readable database archive.' >&2; exit 2; }
if [[ -n ${CW_COMPOSE_COMMAND:-} ]]; then
  compose=("$CW_COMPOSE_COMMAND")
else
  compose=(docker compose)
fi
stack=("${compose[@]}" -f compose.production.yaml "$@")
api=$("${stack[@]}" ps -q api)
for container in $api; do
  running=$(docker inspect --format '{{.State.Running}}' "$container")
  if [[ "$running" != false ]]; then
    echo 'Restore requires a stopped API and a fresh database.' >&2
    exit 1
  fi
done
"${stack[@]}" exec -T db pg_restore --list < "$input" >/dev/null
# Refuse a database containing application or extension objects. Use a new
# project/volume for a restore, so the original database stays available.
empty=$("${stack[@]}" exec -T db psql -XAt -v ON_ERROR_STOP=1 -U containerwatch -d containerwatch \
  -c "SELECT NOT EXISTS (SELECT FROM pg_namespace n WHERE n.nspname NOT IN ('pg_catalog','public','information_schema') AND n.nspname NOT LIKE 'pg_%') AND NOT EXISTS (SELECT FROM pg_class WHERE relnamespace='public'::regnamespace) AND NOT EXISTS (SELECT FROM pg_proc WHERE pronamespace='public'::regnamespace)")
if [[ "$empty" != t ]]; then
  echo 'Restore target is not empty. Start a fresh database volume.' >&2
  exit 1
fi
"${stack[@]}" exec -T db pg_restore --single-transaction --exit-on-error --no-owner --no-privileges \
  -U containerwatch -d containerwatch < "$input"
