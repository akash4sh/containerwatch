#!/usr/bin/env bash
set -euo pipefail
pattern='-----BEGIN ([A-Z ]+ )?PRIVATE KEY-----|gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{50,}|(AKIA|ASIA)[A-Z0-9]{16}|postgres(ql)?://[^:/ ]+:[^@/ ]+@'
set +e
git grep --untracked --exclude-standard -IlE -e "$pattern" -- . ':!scripts/scan-secrets.sh'
status=$?
set -e
case "$status" in
  0) echo 'Credential pattern matched in tracked files.' >&2; exit 1 ;;
  1) echo 'Repository credential pattern scan passed.' ;;
  *) exit "$status" ;;
esac
