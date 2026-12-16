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
  contains deploy/install/docker-compose.yml -- '${NEXUS_HILBERT_CMDB_API_URL:-http://nexus-hilbert-cmdb:8082}'
check "dev compose uses the new CMDB env var first" \
  contains deploy/docker-compose.yml -- '${NEXUS_HILBERT_CMDB_API_URL:-http://nexus-hilbert-cmdb:8082}'
check "dev compose reads the new Grafana bootstrap password first" \
  contains deploy/docker-compose.yml -- '${NEXUS_HILBERT_GRAFANA_BOOTSTRAP_PASSWORD:-'
check "install compose healthchecks /nexus-hilbert-cmdb" \
  contains deploy/install/docker-compose.yml -- '"/nexus-hilbert-cmdb", "--healthcheck"'
check "install compose no longer healthchecks /ongrid-cmdb" \
  lacks deploy/install/docker-compose.yml -- '"/ongrid-cmdb", "--healthcheck"'
check "install prometheus scrapes the new CMDB container name" \
  contains deploy/install/prometheus.yml -- 'nexus-hilbert-cmdb:9102'
check "dev prometheus scrapes the new manager container name" \
  contains deploy/prometheus/prometheus.yml -- "targets: ['nexus-hilbert-manager:9100']"
check "Integrations uses the new Elasticsearch UID" \
  contains web/src/pages/settings/Integrations.tsx -- 'nexus-hilbert-elasticsearch'
check "Integrations no longer uses the old Elasticsearch UID" \
  lacks web/src/pages/settings/Integrations.tsx -- 'ongrid-elasticsearch'
check "File preview hint uses the new CMDB container name" \
  contains web/src/pages/settings/FilePreview.tsx -- 'http://nexus-hilbert-cmdb:8082'
check "Monitor deep links target the renamed dashboard" \
  contains web/src/pages/Monitor.tsx -- "dashboardUid = 'nexus-hilbert-monitor'"
check "Monitor no longer targets the old dashboard UID" \
  lacks web/src/pages/Monitor.tsx -- 'ongrid-monitor'
check "Kubernetes default namespace uses nexus-hilbert" \
  contains web/src/pages/kubernetes/model.ts -- "'nexus-hilbert-system'"
check "Windows install command points at the new installer" \
  contains web/src/lib/installAddresses.ts -- 'nexus-hilbert-edge-installer.exe'
check "Windows install command no longer points at the old installer" \
  lacks web/src/lib/installAddresses.ts -- 'ongrid-edge-installer.exe'

# --- runtime compatibility removed -----------------------------------------
check "envcompat no longer reads the legacy prefix" \
  lacks internal/pkg/envcompat/envcompat.go -- 'ONGRID_'
check "protocol no longer advertises the legacy subprotocol" \
  lacks internal/pkg/protocol/protocol.go -- 'ongrid'
check "webhook no longer sends the legacy signature header" \
  lacks internal/pkg/notify/webhook.go -- 'X-Ongrid-Signature'
check "webshell model no longer uses the legacy user column" \
  lacks internal/manager/model/webshell/model.go -- 'ongrid_user_id'
check "web no longer uses the legacy webshell user field" \
  lacks web/src/api/webshell.ts -- 'ongrid_user_id'
check "Qdrant writes to the rebranded collection" \
  contains internal/manager/biz/knowledge/usecase.go -- 'nexus_hilbert_knowledge'
check "CMDB migration lock uses the rebranded name" \
  contains internal/pkg/dbx/migration_lock.go -- 'nexus_hilbert_cmdb_schema'
check "Slack binding uses the rebranded command" \
  contains internal/manager/biz/imbridge/provider/slack/approval.go -- '/nexus-hilbert-bind'

# --- dev Compose build contexts --------------------------------------------
for dockerfile in deploy/Dockerfile.nexus-hilbert deploy/Dockerfile.nexus-hilbert-cmdb; do
  check "dev compose references an existing $dockerfile" \
    file_exists "$dockerfile"
done
check "dev compose no longer builds a deleted Dockerfile" \
  lacks deploy/docker-compose.yml -- 'Dockerfile.ongrid'

# --- Helm chart -------------------------------------------------------------
check "Helm values use the Harbor repository" \
  contains deploy/kubernetes/nexus-hilbert-edge/values.yaml -- 'harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-edge'
check "Helm helpers default to the Harbor repository" \
  contains deploy/kubernetes/nexus-hilbert-edge/templates/_helpers.tpl -- 'harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-edge'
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

# --- remaining runtime identifiers -----------------------------------------
check "knowledge clones default under nexus-hilbert" \
  contains internal/manager/biz/knowledge/usecase.go -- '/var/lib/nexus-hilbert/repos'
check "Edge packet capture defaults under nexus-hilbert" \
  contains cmd/nexus-hilbert-edge/main.go -- '/var/lib/nexus-hilbert-edge/pcap'
check "LLM spans use the nexus_hilbert attribute" \
  contains internal/pkg/llm/client.go -- 'nexus_hilbert.llm.reasoning_effort'
check "managed log secrets use the nexus-hilbert prefix" \
  contains internal/manager/biz/logs/service.go -- 'nexus-hilbert-managed-logs-es-'
check "Edge upgrade hook defaults to the nexus-hilbert lib dir" \
  contains deploy/install/apply-pending-upgrade.sh -- '/usr/local/lib/nexus-hilbert-edge}'
check "backups default under /var/backups/nexus-hilbert" \
  contains deploy/install/backup.sh -- '/var/backups/nexus-hilbert'
check "Prometheus self-alerts use a nexus-hilbert group" \
  contains deploy/install/prometheus-rules.yml -- 'name: nexus-hilbert-self'
check "Prometheus self-alerts no longer use Ongrid names" \
  lacks deploy/install/prometheus-rules.yml -- 'alert: Ongrid'
check "install Compose container names use the nexus-hilbert prefix" \
  contains deploy/install/docker-compose.yml -- 'container_name: nexus-hilbert-manager'
check "install Compose no longer names a container ongrid" \
  lacks deploy/install/docker-compose.yml -- 'container_name: ongrid'
check "install Compose no longer has an ongrid service key" \
  lacks deploy/install/docker-compose.yml -- '  ongrid:'
check "dev Compose no longer has an ongrid service key" \
  lacks deploy/docker-compose.yml -- '  ongrid:'
check "install Compose no longer has an ongrid-cmdb service key" \
  lacks deploy/install/docker-compose.yml -- '  ongrid-cmdb:'
check "dev Compose container names use the nexus-hilbert prefix" \
  contains deploy/docker-compose.yml -- 'container_name: nexus-hilbert-manager'
check "installer no longer execs the old Grafana container" \
  lacks deploy/install/upgrade.sh -- 'docker exec ongrid-grafana'
check "install Compose mounts edge bundles at the new manager path" \
  contains deploy/install/docker-compose.yml -- '/usr/share/nexus-hilbert/edge-bundles'

if (( FAIL )); then
  printf '\nrebrand integration checks failed\n' >&2
  exit 1
fi
printf '\nall rebrand integration checks passed\n'
