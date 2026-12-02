#!/usr/bin/env bash
# Fixture test for migrate-brand.sh's dry-run planning.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
MIGRATE="$SCRIPT_DIR/../deploy/install/migrate-brand.sh"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/migrate-brand.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

old_dir="$tmp/ongrid"
mkdir -p "$old_dir"
printf 'sentinel\n' >"$old_dir/sentinel.txt"

out=$("$MIGRATE" --dry-run --data-dir "$old_dir" --db-name ongrid)

if [[ "$out" != *"$old_dir -> $tmp/nexus-hilbert"* ]]; then
  echo "migrate-brand test: data dir plan missing" >&2
  printf '%s\n' "$out" >&2
  exit 1
fi
if [[ "$out" != *"ongrid -> nexus_hilbert"* ]]; then
  echo "migrate-brand test: database plan missing" >&2
  printf '%s\n' "$out" >&2
  exit 1
fi
if [[ ! -f "$old_dir/sentinel.txt" ]]; then
  echo "migrate-brand test: dry-run modified the data directory" >&2
  exit 1
fi

db_dir="$tmp/data"
mkdir -p "$db_dir"
printf 'db\n' >"$db_dir/ongrid.db"

"$MIGRATE" --data-dir "$old_dir" --db-name ongrid --db-path "$db_dir/ongrid.db" >/dev/null

if [[ ! -f "$tmp/nexus-hilbert/sentinel.txt" ]]; then
  echo "migrate-brand test: new data directory was not populated" >&2
  exit 1
fi
if [[ ! -f "$old_dir/sentinel.txt" ]]; then
  echo "migrate-brand test: legacy data directory was deleted" >&2
  exit 1
fi
if [[ ! -f "$db_dir/nexus_hilbert.db" ]]; then
  echo "migrate-brand test: new SQLite file was not created" >&2
  exit 1
fi
if [[ ! -f "$db_dir/ongrid.db" ]]; then
  echo "migrate-brand test: legacy SQLite file was deleted" >&2
  exit 1
fi

echo "migrate-brand tests passed"
