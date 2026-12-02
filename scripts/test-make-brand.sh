#!/usr/bin/env bash
# Dry-run the build and image targets to catch stale ongrid names.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$ROOT"

if ! out=$(make -n build docker-nexus-hilbert 2>/dev/null); then
  echo "make-brand test: make dry-run failed" >&2
  exit 1
fi

if grep -qE 'cmd/ongrid|Dockerfile\.ongrid|bin/ongrid' <<<"$out"; then
  echo "make-brand test: stale ongrid build reference" >&2
  grep -nE 'cmd/ongrid|Dockerfile\.ongrid|bin/ongrid' <<<"$out" >&2
  exit 1
fi
if ! grep -q 'cmd/nexus-hilbert' <<<"$out"; then
  echo "make-brand test: nexus-hilbert command missing" >&2
  exit 1
fi
if ! grep -q 'Dockerfile.nexus-hilbert' <<<"$out"; then
  echo "make-brand test: nexus-hilbert Dockerfile missing" >&2
  exit 1
fi

echo "make-brand tests passed"
