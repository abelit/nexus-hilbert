#!/usr/bin/env bash
# Rewrite Go imports from the upstream module path to the fork module path.
#
# Usage:
#   scripts/rename-module.sh            # rewrite the whole repo and go.mod
#   scripts/rename-module.sh --file F   # rewrite one file (tests)
set -euo pipefail

OLD="github.com/ongridio/ongrid"
NEW="github.com/abelit/nexus-hilbert"

rename_file() {
  perl -pi -e "s#\Q${OLD}\E#${NEW}#g" "$1"
}

if [[ "${1:-}" == "--file" ]]; then
  rename_file "${2:?--file requires a path}"
  exit 0
fi

cd "$(git rev-parse --show-toplevel)"
find . -type f -name '*.go' \
  -not -path './.git/*' \
  -not -path './vendor/*' \
  -not -path './.claude/*' \
  -not -path './.superpowers/*' \
  -print0 | xargs -0 -r perl -pi -e "s#\Q${OLD}\E#${NEW}#g"

go mod edit -module "$NEW"
echo "module path rewritten to $NEW"
