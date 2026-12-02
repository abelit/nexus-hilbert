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

# The default SQLite path must point at the legacy file; otherwise a real
# `--data-dir` run silently skips the database it was supposed to copy.
default_plan=$("$MIGRATE" --dry-run --data-dir "$old_dir" --db-name ongrid)
if [[ "$default_plan" != *"./data/ongrid.db -> ./data/nexus_hilbert.db"* ]]; then
  echo "migrate-brand test: default SQLite path is not the legacy file" >&2
  printf '%s\n' "$default_plan" >&2
  exit 1
fi

db_dir="$tmp/data"
mkdir -p "$db_dir"
python3 - "$db_dir/ongrid.db" <<'PY'
import sqlite3
import sys

db = sqlite3.connect(sys.argv[1])
db.execute("CREATE TABLE sentinel (id INTEGER)")
db.commit()
db.close()
PY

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

# A real SQLite copy must rewrite stored alert selectors, and a second run must
# not overwrite the already-migrated file unless --force is explicit.
alert_db="$db_dir/ongrid-alert.db"
python3 - "$alert_db" <<'PY'
import sqlite3
import sys

db = sqlite3.connect(sys.argv[1])
db.execute("CREATE TABLE alert_rules (conditions_json TEXT)")
db.execute("INSERT INTO alert_rules VALUES ('{ongrid_source=\"edge-a\"}')")
db.commit()
db.close()
PY

new_alert_db="$db_dir/nexus_hilbert-alert.db"
"$MIGRATE" --data-dir "$old_dir" --db-name ongrid --db-path "$alert_db" >/dev/null
rewritten=$(python3 - "$new_alert_db" <<'PY'
import sqlite3
import sys

db = sqlite3.connect(sys.argv[1])
print(db.execute("SELECT conditions_json FROM alert_rules").fetchone()[0])
db.close()
PY
)
if [[ "$rewritten" != *'nexus_hilbert_source="edge-a"'* ]]; then
  echo "migrate-brand test: stored alert selectors were not rewritten" >&2
  printf '%s\n' "$rewritten" >&2
  exit 1
fi

printf 'keep\n' >"$new_alert_db"
"$MIGRATE" --data-dir "$old_dir" --db-name ongrid --db-path "$alert_db" >/dev/null
if ! grep -qx 'keep' "$new_alert_db"; then
  echo "migrate-brand test: non-empty target was overwritten without --force" >&2
  exit 1
fi
"$MIGRATE" --data-dir "$old_dir" --db-name ongrid --db-path "$alert_db" --force >/dev/null
if grep -qx 'keep' "$new_alert_db"; then
  echo "migrate-brand test: --force did not replace the target" >&2
  exit 1
fi

echo "migrate-brand tests passed"
