#!/usr/bin/env bash
# Fixture test for the post-clone agent metadata mapping.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/vault-sync.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

mkdir -p "$tmp/src" "$tmp/dst"
cat >"$tmp/src/agent.md" <<'EOF'
---
name: legacy-agent
metadata:
  ongrid:
    min_ongrid_version: ">=0.7.30"
---

# Legacy agent
EOF

BUILTIN_VAULT_DST="$tmp/dst" bash "$SCRIPT_DIR/sync-builtin-vault.sh" "$tmp/src" >/dev/null

grep -q 'nexus_hilbert:' "$tmp/dst/agent.md"
grep -q 'min_nexus_hilbert_version' "$tmp/dst/agent.md"
if grep -q 'min_ongrid_version' "$tmp/dst/agent.md"; then
  echo "sync-builtin-vault test: legacy key was not mapped" >&2
  exit 1
fi

echo "sync-builtin-vault tests passed"
