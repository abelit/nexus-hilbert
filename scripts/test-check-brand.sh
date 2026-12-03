#!/usr/bin/env bash
# Fixture test for check-brand.sh's path/content allowlist behavior.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CHECK="$SCRIPT_DIR/check-brand.sh"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/check-brand.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

printf 'Welcome to Ongrid\n' >"$tmp/bad.txt"
printf 'See https://github.com/ongridio/ongrid for upstream.\n' >"$tmp/allowed.md"
printf 'NEXUS_HILBERT_SECRET_KEY=change-me\n' >"$tmp/legacy.txt"

set +e
out=$("$CHECK" --root "$tmp" 2>&1)
status=$?
set -e

if [[ $status -eq 0 ]]; then
  echo "check-brand test: expected a forbidden hit" >&2
  exit 1
fi
if ! grep -q 'bad.txt' <<<"$out"; then
  echo "check-brand test: bad.txt was not reported:" >&2
  printf '%s\n' "$out" >&2
  exit 1
fi
if grep -q 'allowed.md' <<<"$out"; then
  echo "check-brand test: upstream URL was not allowlisted" >&2
  exit 1
fi
if grep -q 'legacy.txt' <<<"$out"; then
  echo "check-brand test: legacy env name was not allowlisted" >&2
  exit 1
fi

set +e
report_out=$("$CHECK" --root "$tmp" --report 2>&1)
report_status=$?
set -e
if [[ $report_status -ne 0 ]]; then
  echo "check-brand test: --report must exit 0" >&2
  printf '%s\n' "$report_out" >&2
  exit 1
fi
if ! grep -q 'bad.txt' <<<"$report_out"; then
  echo "check-brand test: --report did not list the forbidden file" >&2
  exit 1
fi

clean="$tmp/clean"
mkdir -p "$clean"
printf 'Upstream: https://github.com/ongridio/ongrid\nNEXUS_HILBERT_DATA_DIR=/var/lib/ongrid\n' >"$clean/ok.md"

"$CHECK" --root "$clean"
echo "check-brand tests passed"

# Repo-level notice check
repo_root="$(cd "$SCRIPT_DIR/.." && pwd)"
for needle in "based on" "AGPLv3" "ongridio/ongrid"; do
  if ! grep -qi "$needle" "$repo_root/NOTICE.md" 2>/dev/null; then
    echo "check-brand test: NOTICE.md is missing $needle" >&2
    exit 1
  fi
done
