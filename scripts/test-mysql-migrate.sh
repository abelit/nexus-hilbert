#!/usr/bin/env bash
# Fixture test for the MySQL rename migration used by upgrade.sh.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
MIGRATE_LIB="$SCRIPT_DIR/../deploy/install/mysql-migrate.sh"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/mysql-migrate.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

[[ -r "$MIGRATE_LIB" ]] || fail "missing $MIGRATE_LIB"

mkdir -p "$tmp/install" "$tmp/bin"
cat >"$tmp/install/.env" <<'EOF'
MYSQL_PASSWORD=s3cret
MYSQL_ROOT_PASSWORD=root-secret
EOF

cat >"$tmp/bin/docker" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >>"${FAKE_DOCKER_LOG:?}"

if [[ "${1:-}" != "compose" ]]; then
  printf 'fake docker: unexpected command: %s\n' "$*" >&2
  exit 1
fi
shift
[[ "${1:-}" == "--env-file" ]] && shift 2
sub=${1:-}
shift || true

case "$sub" in
  up)
    exit 0
    ;;
  exec)
    [[ "${1:-}" == "-T" ]] && shift
    [[ "${1:-}" == "mysql" ]] || { printf 'unexpected exec service: %s\n' "${1:-}" >&2; exit 1; }
    shift
    [[ "${1:-}" == "sh" ]] && shift
    [[ "${1:-}" == "-c" ]] && shift
    command=${1:-}
    case "$command" in
      *mysqladmin*)
        exit 0
        ;;
      *information_schema.tables*)
        if [[ "$command" == *table_name=\'alert_rules\'* ]]; then
          printf '%s\n' "${FAKE_ALERT_TABLE:-1}"
        elif [[ "$command" == *table_schema=\'nexus_hilbert\'* ]]; then
          printf '%s\n' "${FAKE_NEW_TABLES:-0}"
        elif [[ "$command" == *table_schema=\'ongrid\'* ]]; then
          printf '%s\n' "${FAKE_OLD_TABLES:-2}"
        else
          printf '0\n'
        fi
        ;;
      *mysqldump*)
        printf 'CREATE TABLE demo (id int);\n'
        ;;
      *mysql*)
        cat >>"${FAKE_SQL_LOG:?}"
        ;;
      *)
        printf 'fake docker: unexpected exec command: %s\n' "$command" >&2
        exit 1
        ;;
    esac
    ;;
  *)
    printf 'fake docker: unsupported compose subcommand: %s\n' "$sub" >&2
    exit 1
    ;;
esac
FAKE
chmod +x "$tmp/bin/docker"

export PATH="$tmp/bin:$PATH"
export FAKE_DOCKER_LOG="$tmp/docker.log"
export FAKE_SQL_LOG="$tmp/sql.log"
: >"$FAKE_DOCKER_LOG"
: >"$FAKE_SQL_LOG"

log_info() { :; }
log_warn() { :; }
log_error() { :; }
INSTALL_DIR="$tmp/install"
ENV_FILE="$INSTALL_DIR/.env"
# shellcheck source=../deploy/install/mysql-migrate.sh
source "$MIGRATE_LIB"

FAKE_NEW_TABLES=0 FAKE_OLD_TABLES=2 FAKE_ALERT_TABLE=1
export FAKE_NEW_TABLES FAKE_OLD_TABLES FAKE_ALERT_TABLE
nexus_hilbert_migrate_mysql

grep -Fq "CREATE USER IF NOT EXISTS 'nexus_hilbert'@'%'" "$FAKE_SQL_LOG" \
  || fail "migration did not create the renamed MySQL user"
grep -Fq "GRANT ALL PRIVILEGES ON \`nexus_hilbert\`.* TO 'nexus_hilbert'@'%'" "$FAKE_SQL_LOG" \
  || fail "migration did not grant the renamed database"
grep -Fq 'mysqldump' "$FAKE_DOCKER_LOG" \
  || fail "migration did not copy the legacy database"
grep -Fq "nexus_hilbert_source" "$FAKE_SQL_LOG" \
  || fail "migration did not rewrite stored alert selectors"

# A second run against a populated new database must not dump over it.
: >"$FAKE_DOCKER_LOG"
: >"$FAKE_SQL_LOG"
FAKE_NEW_TABLES=3 FAKE_OLD_TABLES=2 FAKE_ALERT_TABLE=1
export FAKE_NEW_TABLES FAKE_OLD_TABLES FAKE_ALERT_TABLE
nexus_hilbert_migrate_mysql
if grep -Fq 'mysqldump' "$FAKE_DOCKER_LOG"; then
  fail "migration overwrote a populated nexus_hilbert database"
fi

printf 'mysql-migrate tests passed\n'
