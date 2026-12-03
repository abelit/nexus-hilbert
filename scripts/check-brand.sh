#!/usr/bin/env bash
# Fail on ongrid references outside the reviewed allowlist.
#
# Usage:
#   scripts/check-brand.sh [--root DIR] [--strict] [--report]
#
# --strict is reserved for the P4 cleanup; it currently uses the same
# allowlist. CI runs this script without --report, so a new reference fails
# the build.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ALLOWLIST="$SCRIPT_DIR/brand-allowlist.txt"
ROOT=""
REPORT=0

while (( $# > 0 )); do
  case "$1" in
    --root)
      ROOT=${2:?--root requires a directory}
      shift 2
      ;;
    --strict)
      shift
      ;;
    --report)
      REPORT=1
      shift
      ;;
    *)
      echo "usage: check-brand.sh [--root DIR] [--strict] [--report]" >&2
      exit 2
      ;;
  esac
done

if [[ -z "$ROOT" ]]; then
  ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
fi
cd "$ROOT"

fail=0
while IFS=: read -r file line content; do
  [[ -z "$file" ]] && continue
  rel=${file#./}
  if printf '%s\n' "$rel" | grep -qEf "$ALLOWLIST"; then
    continue
  fi
  if printf '%s\n' "$content" | grep -qEf "$ALLOWLIST"; then
    continue
  fi
  printf '%s:%s:%s\n' "$rel" "$line" "$content"
  fail=1
done < <(grep -RIni \
  --exclude-dir=.git \
  --exclude-dir=.superpowers \
  --exclude-dir=.claude \
  --exclude-dir=node_modules \
  --exclude-dir=bin \
  --exclude-dir=dist \
  --exclude-dir=out \
  --exclude-dir=output \
  --exclude-dir=vendor \
  -I 'ongrid' . || true)

if (( fail != 0 )); then
  if (( REPORT )); then
    echo "check-brand: report mode: forbidden references found (not failing)" >&2
    exit 0
  fi
  echo "check-brand: forbidden ongrid references found (see above)" >&2
  exit 1
fi

echo "check-brand: ok"
