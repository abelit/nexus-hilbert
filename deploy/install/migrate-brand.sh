#!/usr/bin/env bash
# Copy ongrid data into the nexus-hilbert layout without deleting the old
# copies. The old data stays available for rollback and for the N-1 runtime
# fallback.
#
# Usage:
#   migrate-brand.sh [--dry-run] [--data-dir DIR] [--db-name NAME]
#                    [--db-path FILE] [--compose-file FILE] [--mysql]
#
# MySQL uses MYSQL_HOST, MYSQL_TCP_PORT, MYSQL_USER and MYSQL_PWD. The
# password is never placed on the command line.
set -euo pipefail

DATA_DIR="/var/lib/ongrid"
DB_NAME="ongrid"
DB_PATH="./data/nexus_hilbert.db"
COMPOSE_FILE=""
DRY_RUN=0
MIGRATE_MYSQL=0
MYSQL_HOST=${MYSQL_HOST:-127.0.0.1}
MYSQL_PORT=${MYSQL_TCP_PORT:-3306}
MYSQL_USER=${MYSQL_USER:-root}

usage() {
  cat <<'EOF'
usage: migrate-brand.sh [--dry-run] [--data-dir DIR] [--db-name NAME]
                        [--db-path FILE] [--compose-file FILE] [--mysql]

  --dry-run       print the plan without touching files or databases
  --data-dir      legacy data directory (default /var/lib/ongrid)
  --db-name       legacy database name (default ongrid)
  --db-path       legacy SQLite file (default ./data/nexus_hilbert.db)
  --compose-file  optional Compose file to inspect
  --mysql         also copy the MySQL database with mysqldump/mysql
EOF
}

while (( $# > 0 )); do
  case "$1" in
    --dry-run) DRY_RUN=1; shift ;;
    --data-dir) DATA_DIR=${2:?--data-dir requires a path}; shift 2 ;;
    --db-name) DB_NAME=${2:?--db-name requires a name}; shift 2 ;;
    --db-path) DB_PATH=${2:?--db-path requires a path}; shift 2 ;;
    --compose-file) COMPOSE_FILE=${2:?--compose-file requires a path}; shift 2 ;;
    --mysql) MIGRATE_MYSQL=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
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

NEW_DB_PATH=${DB_PATH/ongrid/nexus_hilbert}

cat <<EOF
plan:
  data dir: $DATA_DIR -> $NEW_DATA_DIR
  database: $DB_NAME -> $NEW_DB
  sqlite:   $DB_PATH -> $NEW_DB_PATH
EOF
if [[ -n "$COMPOSE_FILE" ]]; then
  echo "  compose: $COMPOSE_FILE"
fi
if (( MIGRATE_MYSQL )); then
  echo "  mysql:   $MYSQL_USER@$MYSQL_HOST:$MYSQL_PORT/$DB_NAME -> $NEW_DB"
fi

if (( DRY_RUN )); then
  echo "dry-run: no changes"
  exit 0
fi

if [[ -d "$DATA_DIR" ]]; then
  if [[ -e "$NEW_DATA_DIR" ]]; then
    echo "skip data dir: $NEW_DATA_DIR already exists"
  else
    mkdir -p "$(dirname "$NEW_DATA_DIR")"
    cp -a "$DATA_DIR" "$NEW_DATA_DIR"
    echo "copied data dir: $DATA_DIR -> $NEW_DATA_DIR (old retained)"
  fi
else
  echo "skip data dir: $DATA_DIR not found"
fi

if [[ -f "$DB_PATH" && "$NEW_DB_PATH" != "$DB_PATH" ]]; then
  if [[ -e "$NEW_DB_PATH" ]]; then
    echo "skip sqlite: $NEW_DB_PATH already exists"
  else
    mkdir -p "$(dirname "$NEW_DB_PATH")"
    cp -p "$DB_PATH" "$NEW_DB_PATH"
    echo "copied sqlite: $DB_PATH -> $NEW_DB_PATH (old retained)"
  fi
else
  echo "skip sqlite: $DB_PATH not found or unchanged"
fi

if (( MIGRATE_MYSQL )); then
  for bin in mysql mysqldump; do
    command -v "$bin" >/dev/null 2>&1 || {
      echo "migrate-brand: $bin is required for --mysql" >&2
      exit 3
    }
  done
  mysql_args=(-h "$MYSQL_HOST" -P "$MYSQL_PORT" -u "$MYSQL_USER")
  MYSQL_PWD="${MYSQL_PWD:-}" mysql "${mysql_args[@]}" \
    -e "CREATE DATABASE IF NOT EXISTS \`$NEW_DB\` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
  MYSQL_PWD="${MYSQL_PWD:-}" mysqldump "${mysql_args[@]}" \
    --single-transaction --routines --triggers "$DB_NAME" \
    | MYSQL_PWD="${MYSQL_PWD:-}" mysql "${mysql_args[@]}" "$NEW_DB"
  echo "copied MySQL database: $DB_NAME -> $NEW_DB (old retained)"
fi

cat <<'EOF'
manual steps still required:
  - Compose volumes: back up, then recreate with the new project/volume names.
  - Helm: uninstall the old release or set nameOverride before installing the
    new chart; see docs/install/README.md.
EOF
