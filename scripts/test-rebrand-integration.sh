#!/usr/bin/env bash
# Static integration checks for the Nexus Hilbert rebrand.
#
# The rebrand touches shell installers, Compose, Helm and the web UI. Go and
# unit tests cover the application code; these checks pin the cross-file
# wiring that a blind rename can silently break (old database names, deleted
# Dockerfiles, stale Prometheus targets, ignored new env vars).
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
FAIL=0

check() {
  local name=$1
  shift
  if "$@"; then
    printf 'ok   %s\n' "$name"
  else
    printf 'FAIL %s\n' "$name"
    FAIL=1
  fi
}

contains() {
  local file=$1
  shift
  [[ ${1-} == -- ]] && shift
  grep -Fq -- "$1" "$ROOT/$file"
}

lacks() {
  local file=$1
  shift
  [[ ${1-} == -- ]] && shift
  ! grep -Fq -- "$1" "$ROOT/$file"
}

file_exists() {
  [[ -f "$ROOT/$1" ]]
}

# --- backup / restore -------------------------------------------------------
check "backup dumps the new database" \
  contains deploy/install/backup.sh -- '--databases nexus_hilbert'
check "backup does not dump the old database" \
  lacks deploy/install/backup.sh -- '--databases ongrid'
check "backup archives nexus_hilbert.sql.gz" \
  contains deploy/install/backup.sh -- 'mysql/nexus_hilbert.sql.gz'
check "restore reads the new dump" \
  contains deploy/install/restore.sh -- 'mysql/nexus_hilbert.sql.gz'
check "restore still accepts legacy archives" \
  contains deploy/install/restore.sh -- 'mysql/ongrid.sql.gz'

# --- install Compose --------------------------------------------------------
check "install compose uses the new CMDB env var first" \
  contains deploy/install/docker-compose.yml -- '${NEXUS_HILBERT_CMDB_API_URL:-${ONGRID_CMDB_API_URL-http://ongrid-cmdb:8082}}'
check "dev compose uses the new CMDB env var first" \
  contains deploy/docker-compose.yml -- '${NEXUS_HILBERT_CMDB_API_URL:-${ONGRID_CMDB_API_URL-http://ongrid-cmdb:8082}}'
check "dev compose reads the new Grafana bootstrap password first" \
  contains deploy/docker-compose.yml -- '${NEXUS_HILBERT_GRAFANA_BOOTSTRAP_PASSWORD:-${ONGRID_GRAFANA_BOOTSTRAP_PASSWORD-'
check "install compose healthchecks /nexus-hilbert-cmdb" \
  contains deploy/install/docker-compose.yml -- '"/nexus-hilbert-cmdb", "--healthcheck"'
check "install compose no longer healthchecks /ongrid-cmdb" \
  lacks deploy/install/docker-compose.yml -- '"/ongrid-cmdb", "--healthcheck"'
check "install prometheus scrapes the running CMDB service name" \
  contains deploy/install/prometheus.yml -- 'ongrid-cmdb:9102'

# --- dev Compose build contexts --------------------------------------------
for dockerfile in deploy/Dockerfile.nexus-hilbert deploy/Dockerfile.nexus-hilbert-cmdb; do
  check "dev compose references an existing $dockerfile" \
    file_exists "$dockerfile"
done
check "dev compose no longer builds a deleted Dockerfile" \
  lacks deploy/docker-compose.yml -- 'Dockerfile.ongrid'

# --- Helm chart -------------------------------------------------------------
check "Helm values use the Harbor repository" \
  contains deploy/kubernetes/nexus-hilbert-edge/values.yaml -- 'harbor.aiops.cgzair.com/nexus-hilbert/nexus-hilbert-edge'
check "Helm helpers default to the Harbor repository" \
  contains deploy/kubernetes/nexus-hilbert-edge/templates/_helpers.tpl -- 'harbor.aiops.cgzair.com/nexus-hilbert/nexus-hilbert-edge'
check "Helm chart has no CNB repository" \
  lacks deploy/kubernetes/nexus-hilbert-edge/values.yaml -- 'docker.cnb.cool/nexus-hilbertio'
check "Helm helpers have no CNB repository" \
  lacks deploy/kubernetes/nexus-hilbert-edge/templates/_helpers.tpl -- 'docker.cnb.cool/nexus-hilbertio'

# --- Edge assets ------------------------------------------------------------
check "thin packages fetch Edge assets from GitHub releases" \
  contains deploy/install/edge/fetch-edge-assets.sh -- 'github.com/abelit/nexus-hilbert/releases/download'
check "thin packages no longer default to CNB" \
  lacks deploy/install/edge/fetch-edge-assets.sh -- 'cnb.cool/ongridio/ongrid-edge'

# --- dashboard / preset wiring ---------------------------------------------
check "rule presets use the renamed Prometheus job" \
  contains web/src/lib/rule_presets.ts -- 'job="nexus-hilbert-manager"'
check "alert rule examples use the renamed Prometheus job" \
  contains web/src/pages/AlertRules.tsx -- 'job="nexus-hilbert-manager"'
check "web no longer references the old Prometheus job" \
  lacks web/src/lib/rule_presets.ts -- 'job="ongrid-manager"'
check "manager Grafana sync uses the new datasource UID" \
  contains internal/manager/biz/grafana/service.go -- '"nexus-hilbert-prometheus"'
check "manager Grafana sync no longer uses the old datasource UID" \
  lacks internal/manager/biz/grafana/service.go -- '"ongrid-prometheus"'

# --- upgrade / data migration ----------------------------------------------
check "migrate-brand defaults to the legacy SQLite file" \
  contains deploy/install/migrate-brand.sh -- 'DB_PATH="./data/ongrid.db"'
check "migrate-brand rewrites stored alert label selectors" \
  contains deploy/install/migrate-brand.sh -- 'nexus_hilbert_source'
check "migrate-brand refuses to overwrite a non-empty new MySQL database" \
  contains deploy/install/migrate-brand.sh -- 'information_schema.tables'
check "package ships migrate-brand.sh" \
  contains dist/package.sh -- 'migrate-brand.sh'
check "upgrade migrates an existing MySQL database/user" \
  contains deploy/install/upgrade.sh -- 'nexus_hilbert_migrate_mysql'
check "package ships mysql-migrate.sh" \
  contains dist/package.sh -- 'mysql-migrate.sh'
check "Linux Edge install copies legacy state" \
  contains deploy/install/edge/install.sh -- '/var/lib/ongrid-edge'
check "Windows Edge supervisor copies legacy ProgramData" \
  contains cmd/nexus-hilbert-edge-supervisor/install_windows.go -- 'ongrid-edge'

if (( FAIL )); then
  printf '\nrebrand integration checks failed\n' >&2
  exit 1
fi
printf '\nall rebrand integration checks passed\n'
