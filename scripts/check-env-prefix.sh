#!/usr/bin/env bash
# Fail when production code still reads raw ONGRID_* environment variables.
# The envcompat package is the only place allowed to know the legacy prefix.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

hits=$(git grep -nE 'os\.(Getenv|LookupEnv)\("ONGRID_' -- '*.go' \
  | grep -v '^internal/pkg/envcompat/' \
  | grep -v '^internal/pkg/protocol/' \
  | grep -v '^tools/envcodemod/' \
  | grep -v '^tools/legacy-spike/' || true)

if [[ -n "$hits" ]]; then
  printf '%s\n' "$hits"
  echo "check-env-prefix: raw ONGRID env reads remain; use internal/pkg/envcompat" >&2
  exit 1
fi

echo "check-env-prefix: ok"
