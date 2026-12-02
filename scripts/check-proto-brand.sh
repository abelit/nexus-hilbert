#!/usr/bin/env bash
# Fail when api/ protos still use the upstream package or go_package names.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$ROOT"

hits=$(find api -type f -name '*.proto' -exec grep -nHE \
  '^package (ongrid|manager)\.|go_package = "github\.com/(ongridio|singchia)/ongrid' {} + || true)

if [[ -n "$hits" ]]; then
  printf '%s\n' "$hits"
  echo "check-proto-brand: api protos still use ongrid names" >&2
  exit 1
fi

echo "check-proto-brand: ok"
