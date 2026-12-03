#!/usr/bin/env bash
# Fixture test for rename-module.sh's file rewriting.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RENAME="$SCRIPT_DIR/rename-module.sh"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/rename-module.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

sample="$tmp/sample.go"
cat >"$sample" <<'EOF'
package sample

import "github.com/ongridio/ongrid/internal/pkg/errs"

var _ = "github.com/singchia/ongrid"
EOF

"$RENAME" --file "$sample"

if ! grep -q 'github.com/abelit/nexus-hilbert/internal/pkg/errs' "$sample"; then
  echo "rename-module test: new module import missing" >&2
  exit 1
fi
if grep -q 'github.com/ongridio/ongrid' "$sample"; then
  echo "rename-module test: old module import remains" >&2
  exit 1
fi
if ! grep -q 'github.com/singchia/ongrid' "$sample"; then
  echo "rename-module test: upstream provenance was modified" >&2
  exit 1
fi

echo "rename-module tests passed"
