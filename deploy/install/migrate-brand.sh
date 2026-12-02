#!/usr/bin/env bash
# Plan (and, after P3, perform) the ongrid -> nexus-hilbert data migration.
#
# P0 only implements --dry-run. The destructive steps land with the
# runtime-contract switch and must be backed up before they run.
set -euo pipefail

DATA_DIR="/var/lib/ongrid"
DB_NAME="ongrid"
COMPOSE_FILE=""
DRY_RUN=0

usage() {
  cat <<'EOF'
usage: migrate-brand.sh [--dry-run] [--data-dir DIR] [--db-name NAME] [--compose-file FILE]

  --dry-run       print the plan without touching files or databases
  --data-dir      legacy data directory (default /var/lib/ongrid)
  --db-name       legacy database name (default ongrid)
  --compose-file  optional Compose file to inspect
EOF
}

while (( $# > 0 )); do
  case "$1" in
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    --data-dir)
      DATA_DIR=${2:?--data-dir requires a path}
      shift 2
      ;;
    --db-name)
      DB_NAME=${2:?--db-name requires a name}
      shift 2
      ;;
    --compose-file)
      COMPOSE_FILE=${2:?--compose-file requires a path}
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      usage >&2
      exit 2
      ;;
  esac
done

NEW_DATA_DIR=${DATA_DIR/ongrid/nexus-hilbert}
if [[ "$NEW_DATA_DIR" == "$DATA_DIR" ]]; then
  echo "migrate-brand: data dir does not contain 'ongrid': $DATA_DIR" >&2
  exit 2
fi

NEW_DB=${DB_NAME/ongrid/nexus_hilbert}
if [[ "$NEW_DB" == "$DB_NAME" ]]; then
  echo "migrate-brand: database name does not contain 'ongrid': $DB_NAME" >&2
  exit 2
fi

cat <<EOF
plan:
  data dir: $DATA_DIR -> $NEW_DATA_DIR
  database: $DB_NAME -> $NEW_DB
EOF

if [[ -n "$COMPOSE_FILE" ]]; then
  echo "  compose: $COMPOSE_FILE"
fi

cat <<'EOF'
steps:
  1. back up the database and data directory
  2. move or copy the data directory to the new path
  3. rename database tables, or migrate the SQLite file
  4. update Compose volumes and Helm values
EOF

if (( DRY_RUN )); then
  echo "dry-run: no changes"
  exit 0
fi

echo "migrate-brand: destructive migration is implemented in the P3 task" >&2
exit 3
