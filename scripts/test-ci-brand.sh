#!/usr/bin/env bash
# Fail when CI metadata still points at the upstream command path or repo.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$ROOT"

fail=0
check() {
  local pattern=$1
  if grep -RIn "$pattern" .github CODEOWNERS .go-arch-lint.yml 2>/dev/null; then
    echo "ci-brand test: stale reference: $pattern" >&2
    fail=1
  fi
}

check 'cmd/ongrid'
check 'ongrid-commit-policy'
check 'github.com/ongridio/ongrid'

if (( fail != 0 )); then
  exit 1
fi
echo "ci-brand tests passed"
