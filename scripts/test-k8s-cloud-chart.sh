#!/usr/bin/env bash
set -euo pipefail

chart_dir=${1:-deploy/kubernetes/nexus-hilbert}
chart_package=${2:-bin/k8s/nexus-hilbert.tgz}
version=${3:-}
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

common_args=(
  --namespace nexus-hilbert-system
  --set-string config.publicURL=https://nxhilbert.example.com
)

extract_source() {
  local source=$1
  local input=$2
  local output=$3
  awk -v marker="# Source: ${source}" '
    $0 == marker { capture = 1; next }
    capture && /^---$/ { exit }
    capture { print }
  ' "$input" >"$output"
}

expect_template_failure() {
  local expected=$1
  shift
  if "$@" >"$tmp_dir/failure.log" 2>&1; then
    echo "expected Helm template failure containing: $expected" >&2
    exit 1
  fi
  grep -Fq "$expected" "$tmp_dir/failure.log"
}

if ! cmp -s "$repo_root/deploy/install/prometheus-rules.yml" "$chart_dir/files/prometheus-rules.yml"; then
  echo "chart Prometheus rules drifted from deploy/install/prometheus-rules.yml" >&2
  exit 1
fi

tar -tzf "$chart_package" >"$tmp_dir/package.list"
grep -Fxq 'nexus-hilbert/Chart.yaml' "$tmp_dir/package.list"
tar -xOf "$chart_package" nexus-hilbert/Chart.yaml >"$tmp_dir/Chart.yaml"
grep -Fxq 'name: nexus-hilbert' "$tmp_dir/Chart.yaml"
if [[ -n "$version" ]]; then
  chart_version="${version#v}"
  grep -Fxq "version: ${chart_version}" "$tmp_dir/Chart.yaml"
  grep -Fxq "appVersion: \"${version}\"" "$tmp_dir/Chart.yaml"
fi

manifests_dir="${chart_dir%/}/manifests"
for file in namespace.yaml kustomization.yaml pv-local.yaml manager.yaml cmdb.yaml kkfileview.yaml web.yaml mysql.yaml frontier.yaml qdrant.yaml create-secrets.sh; do
  test -f "$manifests_dir/$file"
done
test ! -e "$manifests_dir/prometheus.yaml"
! grep -Fq -- '- prometheus.yaml' "$manifests_dir/kustomization.yaml"
test -x "$manifests_dir/create-secrets.sh"
grep -Fq 'NEXUS_HILBERT_DB_DSN=' "$manifests_dir/create-secrets.sh"
grep -Fq 'aiops-wildcard-tls' "$manifests_dir/create-secrets.sh"
grep -Fq 'name: cgzair-aiops' "$manifests_dir/namespace.yaml"
grep -Fq 'namespace: cgzair-aiops' "$manifests_dir/kustomization.yaml"
grep -Fq 'namespace: cgzair-aiops' "$manifests_dir/manager.yaml"
grep -Fq 'NEXUS_HILBERT_PUBLIC_URL: "https://nxhilbert.aiops.cgzair.com"' "$manifests_dir/manager.yaml"
grep -Fq 'NEXUS_HILBERT_PROM_QUERY_URL: "https://prom.aiops.cgzair.com"' "$manifests_dir/manager.yaml"
grep -Fq 'NEXUS_HILBERT_PROM_TLS_INSECURE: "true"' "$manifests_dir/manager.yaml"
grep -Fq 'NEXUS_HILBERT_GRAFANA_INTERNAL_URL: "https://grafana.aiops.cgzair.com"' "$manifests_dir/manager.yaml"
grep -Fq 'NEXUS_HILBERT_GRAFANA_TLS_INSECURE: "true"' "$manifests_dir/manager.yaml"
grep -Fq 'NEXUS_HILBERT_K8S_CHART_TLS_INSECURE: "true"' "$manifests_dir/manager.yaml"
grep -Fq 'host: "nxhilbert.aiops.cgzair.com"' "$manifests_dir/web.yaml"
! grep -Fq 'prometheus_backend' "$manifests_dir/web.yaml"
! grep -Eq 'kind: Secret|helm\.sh/chart' "$manifests_dir"/*.yaml
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:skills-install-fix-20270102-r2"' "$manifests_dir/manager.yaml"
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-cmdb:topology-label-20270101"' "$manifests_dir/cmdb.yaml"
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:skills-install-fix-20270102-r2"' "$manifests_dir/web.yaml"
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/kkfileview:5.1.0"' "$manifests_dir/kkfileview.yaml"
grep -Fq 'host: "nxpreview.aiops.cgzair.com"' "$manifests_dir/kkfileview.yaml"
grep -Fq 'name: nexus-hilbert-web' "$manifests_dir/kkfileview.yaml"
grep -Fq 'path: /file-preview' "$manifests_dir/kkfileview.yaml"
grep -Fq "frame-ancestors 'self' https://nxhilbert.aiops.cgzair.com" "$manifests_dir/web.yaml"
grep -Fq 'server nexus-hilbert-kkfileview:8012;' "$manifests_dir/web.yaml"
grep -Fq 'location /file-preview/' "$manifests_dir/web.yaml"
grep -Fq "sub_filter 'file = new URL(file).href;' 'file = new URL(file, document.location.href).href;';" "$manifests_dir/web.yaml"
grep -Fq 'NEXUS_HILBERT_CMDB_FILE_PREVIEW_URL' "$manifests_dir/cmdb.yaml"
grep -Fq 'value: "/file-preview/onlinePreview"' "$manifests_dir/cmdb.yaml"
grep -Fq 'value: "http://nexus-hilbert-kkfileview:8012"' "$manifests_dir/cmdb.yaml"
grep -Fq -- '- kkfileview.yaml' "$manifests_dir/kustomization.yaml"
grep -Fq 'ingressClassName: nginx' "$manifests_dir/web.yaml"
grep -Fq 'secretName: aiops-wildcard-tls' "$manifests_dir/web.yaml"
grep -Fq 'path: "/data/k8s/nexus-hilbert/manager"' "$manifests_dir/pv-local.yaml"
grep -Fq 'name: "nexus-hilbert-manager-data"' "$manifests_dir/pv-local.yaml"
grep -Fq 'storageClassName: ""' "$manifests_dir/pv-local.yaml"
grep -Fq -- '- pv-local.yaml' "$manifests_dir/kustomization.yaml"

helm lint "$chart_dir" "${common_args[@]}"

helm template nexus-hilbert "$chart_package" "${common_args[@]}" >"$tmp_dir/default.yaml"
for source in \
  manager-deployment.yaml \
  manager-service.yaml \
  manager-pvc.yaml \
  manager-configmap.yaml \
  cmdb-deployment.yaml \
  cmdb-service.yaml \
  cmdb-pvc.yaml \
  kkfileview-deployment.yaml \
  kkfileview-service.yaml \
  kkfileview-ingress.yaml \
  web-deployment.yaml \
  web-service.yaml \
  web-configmap.yaml \
  mysql-deployment.yaml \
  mysql-service.yaml \
  mysql-pvc.yaml \
  frontier-deployment.yaml \
  frontier-service.yaml \
  frontier-configmap.yaml \
  qdrant-deployment.yaml \
  qdrant-service.yaml \
  qdrant-pvc.yaml \
  web-ingress.yaml \
  storage-pv.yaml \
  secret.yaml; do
  grep -q "# Source: nexus-hilbert/templates/${source}" "$tmp_dir/default.yaml"
done
for source in prometheus-deployment.yaml prometheus-service.yaml prometheus-configmap.yaml prometheus-pvc.yaml; do
  ! grep -q "# Source: nexus-hilbert/templates/${source}" "$tmp_dir/default.yaml"
done
grep -Fq 'host: "nxhilbert.aiops.cgzair.com"' "$tmp_dir/default.yaml"
grep -Fq 'ingressClassName: nginx' "$tmp_dir/default.yaml"
grep -Fq 'secretName: aiops-wildcard-tls' "$tmp_dir/default.yaml"
grep -Fq 'host: "nxpreview.aiops.cgzair.com"' "$tmp_dir/default.yaml"
grep -Fq 'path: /file-preview' "$tmp_dir/default.yaml"
! grep -q 'ssl_certificate' "$tmp_dir/default.yaml"
test "$(grep -c '^kind: PersistentVolume$' "$tmp_dir/default.yaml")" -eq 4
grep -Fq 'path: "/data/k8s/nexus-hilbert/manager"' "$tmp_dir/default.yaml"
grep -Fq '"aiops-node-172030006099"' "$tmp_dir/default.yaml"
grep -Fq 'storageClassName: ""' "$tmp_dir/default.yaml"

# Plain `helm template` defaults to namespace cgzair-aiops, the product domain,
# and the Namespace resource because the release namespace differs.
helm template nexus-hilbert "$chart_package" >"$tmp_dir/plain-default.yaml"
grep -q '# Source: nexus-hilbert/templates/namespace.yaml' "$tmp_dir/plain-default.yaml"
grep -Fq 'name: cgzair-aiops' "$tmp_dir/plain-default.yaml"
grep -Fq 'namespace: cgzair-aiops' "$tmp_dir/plain-default.yaml"
extract_source 'nexus-hilbert/templates/manager-configmap.yaml' "$tmp_dir/plain-default.yaml" "$tmp_dir/plain-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PUBLIC_URL: "https://nxhilbert.aiops.cgzair.com"' "$tmp_dir/plain-manager-config.yaml"
grep -Fq 'host: "nxhilbert.aiops.cgzair.com"' "$tmp_dir/plain-default.yaml"
! grep -q 'namespace: default' "$tmp_dir/plain-default.yaml"

if [[ -n "$version" ]]; then
  grep -Fq "image: \"harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:${version}\"" "$tmp_dir/default.yaml"
  grep -Fq "image: \"harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-cmdb:${version}\"" "$tmp_dir/default.yaml"
  grep -Fq "image: \"harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:${version}\"" "$tmp_dir/default.yaml"
fi
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/mysql:8.0"' "$tmp_dir/default.yaml"
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/frontier:1.2.6"' "$tmp_dir/default.yaml"
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/qdrant:v1.11.3"' "$tmp_dir/default.yaml"
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/kkfileview:5.1.0"' "$tmp_dir/default.yaml"

extract_source 'nexus-hilbert/templates/secret.yaml' "$tmp_dir/default.yaml" "$tmp_dir/secret.yaml"
for key in \
  NEXUS_HILBERT_JWT_SECRET \
  NEXUS_HILBERT_SECRET_KEY \
  NEXUS_HILBERT_ADMIN_EMAIL \
  NEXUS_HILBERT_ADMIN_PASSWORD \
  NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET \
  NEXUS_HILBERT_DB_DSN \
  MYSQL_ROOT_PASSWORD \
  MYSQL_PASSWORD \
  MYSQL_DATABASE \
  MYSQL_USER; do
  grep -Eq "^  ${key}: \"[A-Za-z0-9+/=]+\"$" "$tmp_dir/secret.yaml"
done

extract_source 'nexus-hilbert/templates/manager-configmap.yaml' "$tmp_dir/default.yaml" "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_HTTP_ADDR: ":8080"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_METRICS_ADDR: ":9100"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_FRONTIER_ADDR: "nexus-hilbert-frontier:40011"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_FRONTIER_DISABLED: "false"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_CMDB_API_URL: "http://nexus-hilbert-cmdb:8082"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_ENABLED: "true"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_URL: "https://prom.aiops.cgzair.com"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_QUERY_URL: "https://prom.aiops.cgzair.com"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_TLS_INSECURE: "true"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_GRAFANA_INTERNAL_URL: "https://grafana.aiops.cgzair.com"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_GRAFANA_TLS_INSECURE: "true"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_K8S_CHART_TLS_INSECURE: "true"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_QDRANT_URL: "http://nexus-hilbert-qdrant:6333"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_ADMIN_EMAIL: "admin@nexus-hilbert.local"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PUBLIC_URL: "https://nxhilbert.example.com"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_LOG_QUERY_URL: "off"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_TRACE_QUERY_URL: "off"' "$tmp_dir/manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROFILE_QUERY_URL: "off"' "$tmp_dir/manager-config.yaml"

extract_source 'nexus-hilbert/templates/manager-deployment.yaml' "$tmp_dir/default.yaml" "$tmp_dir/manager.yaml"
grep -Fq 'type: Recreate' "$tmp_dir/manager.yaml"
grep -Fq 'path: /healthz' "$tmp_dir/manager.yaml"
grep -Fq 'path: /readyz' "$tmp_dir/manager.yaml"
grep -Fq 'runAsNonRoot: true' "$tmp_dir/manager.yaml"
grep -Fq 'runAsUser: 65532' "$tmp_dir/manager.yaml"
grep -Fq 'claimName: nexus-hilbert-manager-data' "$tmp_dir/manager.yaml"
grep -Fq 'name: nexus-hilbert-manager-config' "$tmp_dir/manager.yaml"
grep -Fq 'name: nexus-hilbert-secrets' "$tmp_dir/manager.yaml"
grep -Fq 'key: NEXUS_HILBERT_DB_DSN' "$tmp_dir/manager.yaml"
grep -Fq 'key: NEXUS_HILBERT_JWT_SECRET' "$tmp_dir/manager.yaml"
grep -Fq 'key: NEXUS_HILBERT_ADMIN_EMAIL' "$tmp_dir/manager.yaml"

extract_source 'nexus-hilbert/templates/cmdb-deployment.yaml' "$tmp_dir/default.yaml" "$tmp_dir/cmdb.yaml"
grep -Fq 'containerPort: 8082' "$tmp_dir/cmdb.yaml"
grep -Fq 'containerPort: 9102' "$tmp_dir/cmdb.yaml"
grep -Fq 'path: /readyz' "$tmp_dir/cmdb.yaml"
grep -Fq 'NEXUS_HILBERT_CMDB_FILE_FETCH_BASE_URL' "$tmp_dir/cmdb.yaml"
grep -Fq 'value: "http://nexus-hilbert-cmdb:8082"' "$tmp_dir/cmdb.yaml"
grep -Fq 'NEXUS_HILBERT_CMDB_FILE_PREVIEW_URL' "$tmp_dir/cmdb.yaml"
grep -Fq 'value: "/file-preview/onlinePreview"' "$tmp_dir/cmdb.yaml"
grep -Fq 'NEXUS_HILBERT_CMDB_FILE_PREVIEW_INTERNAL_URL' "$tmp_dir/cmdb.yaml"
grep -Fq 'value: "http://nexus-hilbert-kkfileview:8012"' "$tmp_dir/cmdb.yaml"
grep -Fq 'claimName: nexus-hilbert-cmdb-files' "$tmp_dir/cmdb.yaml"

extract_source 'nexus-hilbert/templates/kkfileview-deployment.yaml' "$tmp_dir/default.yaml" "$tmp_dir/kkfileview.yaml"
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/kkfileview:5.1.0"' "$tmp_dir/kkfileview.yaml"
grep -Fq 'containerPort: 8012' "$tmp_dir/kkfileview.yaml"
grep -Fq 'value: /file-preview' "$tmp_dir/kkfileview.yaml"
grep -Fq 'value: "Nexus Hilbert"' "$tmp_dir/kkfileview.yaml"
extract_source 'nexus-hilbert/templates/kkfileview-service.yaml' "$tmp_dir/default.yaml" "$tmp_dir/kkfileview-service.yaml"
grep -Fq 'port: 8012' "$tmp_dir/kkfileview-service.yaml"

extract_source 'nexus-hilbert/templates/web-configmap.yaml' "$tmp_dir/default.yaml" "$tmp_dir/web-config.yaml"
grep -Fq 'listen 8080 default_server;' "$tmp_dir/web-config.yaml"
grep -Fq 'server nexus-hilbert-manager:8080;' "$tmp_dir/web-config.yaml"
grep -Fq 'server nexus-hilbert-cmdb:8082;' "$tmp_dir/web-config.yaml"
! grep -Fq 'server nexus-hilbert-prometheus:9090;' "$tmp_dir/web-config.yaml"
grep -Fq 'location /api/v1/cmdb/' "$tmp_dir/web-config.yaml"
grep -Fq 'server nexus-hilbert-kkfileview:8012;' "$tmp_dir/web-config.yaml"
grep -Fq 'location /file-preview/' "$tmp_dir/web-config.yaml"
grep -Fq "sub_filter 'src=\"viewer.mjs\"' 'src=\"viewer.mjs?v=utf8fix\"';" "$tmp_dir/web-config.yaml"
grep -Fq "sub_filter 'file = new URL(file).href;' 'file = new URL(file, document.location.href).href;';" "$tmp_dir/web-config.yaml"
grep -Fq "frame-ancestors 'self' https://nxhilbert.example.com" "$tmp_dir/web-config.yaml"
grep -Fq 'location = /cmdb-readyz' "$tmp_dir/web-config.yaml"
grep -Fq 'location = /internal/edge/enroll' "$tmp_dir/web-config.yaml"
! grep -Fq 'location /prometheus/' "$tmp_dir/web-config.yaml"
! grep -Fq 'location = /prometheus/api/v1/write' "$tmp_dir/web-config.yaml"
grep -Fq 'X-Forwarded-Proto $forwarded_proto' "$tmp_dir/web-config.yaml"
! grep -q 'location = /loki/api/v1/push' "$tmp_dir/web-config.yaml"
! grep -q 'location = /v1/traces' "$tmp_dir/web-config.yaml"
! grep -q 'location = /v1development/profiles' "$tmp_dir/web-config.yaml"

extract_source 'nexus-hilbert/templates/mysql-deployment.yaml' "$tmp_dir/default.yaml" "$tmp_dir/mysql.yaml"
grep -Fq 'runAsUser: 999' "$tmp_dir/mysql.yaml"
grep -Fq 'mysqladmin ping' "$tmp_dir/mysql.yaml"
grep -Fq 'name: MYSQL_ROOT_PASSWORD' "$tmp_dir/mysql.yaml"
grep -Fq 'name: MYSQL_PASSWORD' "$tmp_dir/mysql.yaml"
grep -Fq 'key: MYSQL_DATABASE' "$tmp_dir/mysql.yaml"
grep -Fq 'key: MYSQL_USER' "$tmp_dir/mysql.yaml"
grep -Fq 'claimName: nexus-hilbert-mysql-data' "$tmp_dir/mysql.yaml"
grep -Fq 'mountPath: /var/run/mysqld' "$tmp_dir/mysql.yaml"

extract_source 'nexus-hilbert/templates/frontier-configmap.yaml' "$tmp_dir/default.yaml" "$tmp_dir/frontier-config.yaml"
grep -Fq 'addr: 0.0.0.0:40012' "$tmp_dir/frontier-config.yaml"
grep -Fq 'addr: 0.0.0.0:40011' "$tmp_dir/frontier-config.yaml"
grep -Fq 'edgeid_alloc_when_no_idservice_on: false' "$tmp_dir/frontier-config.yaml"
! grep -q 'nexus-hilbert-frontier-tunnel' "$tmp_dir/default.yaml"

test "$(grep -F -c 'kind: PersistentVolumeClaim' "$tmp_dir/default.yaml")" -eq 4
for claim in \
  nexus-hilbert-manager-data \
  nexus-hilbert-cmdb-files \
  nexus-hilbert-mysql-data \
  nexus-hilbert-qdrant-data; do
  grep -Fq "name: ${claim}" "$tmp_dir/default.yaml"
done

# The bundled single-replica Prometheus remains available as an opt-in.
helm template nexus-hilbert "$chart_package" "${common_args[@]}" \
  --set prometheus.enabled=true >"$tmp_dir/bundled-prom.yaml"
for source in prometheus-deployment.yaml prometheus-service.yaml prometheus-configmap.yaml prometheus-pvc.yaml; do
  grep -q "# Source: nexus-hilbert/templates/${source}" "$tmp_dir/bundled-prom.yaml"
done
grep -Fq 'image: "harbor.aiops.cgzair.com/aiopsnexusnova/prometheus:v2.54.0"' "$tmp_dir/bundled-prom.yaml"
test "$(grep -c '^kind: PersistentVolume$' "$tmp_dir/bundled-prom.yaml")" -eq 5
extract_source 'nexus-hilbert/templates/prometheus-configmap.yaml' "$tmp_dir/bundled-prom.yaml" "$tmp_dir/prometheus-config.yaml"
grep -Fq "targets: ['nexus-hilbert-manager:9100']" "$tmp_dir/prometheus-config.yaml"
grep -Fq "targets: ['nexus-hilbert-cmdb:9102']" "$tmp_dir/prometheus-config.yaml"
grep -Fq 'NexusHilbertManagerDown' "$tmp_dir/prometheus-config.yaml"
extract_source 'nexus-hilbert/templates/prometheus-deployment.yaml' "$tmp_dir/bundled-prom.yaml" "$tmp_dir/prometheus.yaml"
grep -Fq -- '--web.route-prefix=/prometheus/' "$tmp_dir/prometheus.yaml"
grep -Fq 'claimName: nexus-hilbert-prometheus-data' "$tmp_dir/prometheus.yaml"
extract_source 'nexus-hilbert/templates/manager-configmap.yaml' "$tmp_dir/bundled-prom.yaml" "$tmp_dir/bundled-prom-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_URL: "http://nexus-hilbert-prometheus:9090/prometheus"' "$tmp_dir/bundled-prom-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_QUERY_URL: "http://nexus-hilbert-prometheus:9090/prometheus"' "$tmp_dir/bundled-prom-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_TLS_INSECURE: "false"' "$tmp_dir/bundled-prom-manager-config.yaml"
extract_source 'nexus-hilbert/templates/web-configmap.yaml' "$tmp_dir/bundled-prom.yaml" "$tmp_dir/bundled-prom-web-config.yaml"
grep -Fq 'server nexus-hilbert-prometheus:9090;' "$tmp_dir/bundled-prom-web-config.yaml"
grep -Fq 'location /prometheus/' "$tmp_dir/bundled-prom-web-config.yaml"
grep -Fq 'location = /prometheus/api/v1/write' "$tmp_dir/bundled-prom-web-config.yaml"

# An existing Secret disables the chart-managed Secret and is referenced directly.
helm template existing-secret "$chart_package" "${common_args[@]}" \
  --set-string secrets.existingSecret=my-secrets >"$tmp_dir/existing-secret.yaml"
! grep -q '^kind: Secret' "$tmp_dir/existing-secret.yaml"
grep -Fq 'name: my-secrets' "$tmp_dir/existing-secret.yaml"

# External dependencies must work without the bundled MySQL, Prometheus, Qdrant,
# or Frontier workloads.
helm template external-deps "$chart_package" "${common_args[@]}" \
  --set mysql.enabled=false \
  --set-string database.host=mysql.example.internal \
  --set database.port=3307 \
  --set prometheus.enabled=false \
  --set-string prometheus.external.url=http://prom.example:9090 \
  --set prometheus.external.tlsInsecure=false \
  --set qdrant.enabled=false \
  --set-string qdrant.external.url=http://qdrant.example:6333 \
  --set frontier.enabled=false >"$tmp_dir/external.yaml"
for source in mysql-deployment.yaml mysql-service.yaml mysql-pvc.yaml \
  prometheus-deployment.yaml prometheus-service.yaml prometheus-pvc.yaml \
  qdrant-deployment.yaml qdrant-service.yaml qdrant-pvc.yaml \
  frontier-deployment.yaml frontier-service.yaml frontier-configmap.yaml; do
  ! grep -q "# Source: nexus-hilbert/templates/${source}" "$tmp_dir/external.yaml"
done
extract_source 'nexus-hilbert/templates/manager-configmap.yaml' "$tmp_dir/external.yaml" "$tmp_dir/external-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_ENABLED: "true"' "$tmp_dir/external-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_URL: "http://prom.example:9090"' "$tmp_dir/external-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_TLS_INSECURE: "false"' "$tmp_dir/external-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_QDRANT_URL: "http://qdrant.example:6333"' "$tmp_dir/external-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_FRONTIER_DISABLED: "true"' "$tmp_dir/external-manager-config.yaml"
extract_source 'nexus-hilbert/templates/secret.yaml' "$tmp_dir/external.yaml" "$tmp_dir/external-secret.yaml"
dsn_b64=$(awk '$1 == "NEXUS_HILBERT_DB_DSN:" { gsub(/"/, "", $2); print $2; exit }' "$tmp_dir/external-secret.yaml")
dsn=$(printf '%s' "$dsn_b64" | base64 -d)
case "$dsn" in
  *"@tcp(mysql.example.internal:3307)/nexus_hilbert?"*) ;;
  *)
    echo "unexpected external DSN: $dsn" >&2
    exit 1
    ;;
esac
extract_source 'nexus-hilbert/templates/web-configmap.yaml' "$tmp_dir/external.yaml" "$tmp_dir/external-web-config.yaml"
! grep -q 'server nexus-hilbert-prometheus:9090;' "$tmp_dir/external-web-config.yaml"
! grep -q 'location /prometheus/' "$tmp_dir/external-web-config.yaml"

# Disabling optional services without external URLs must leave them wired off.
helm template no-optional "$chart_package" "${common_args[@]}" \
  --set prometheus.enabled=false \
  --set-string prometheus.external.url= \
  --set qdrant.enabled=false >"$tmp_dir/no-optional.yaml"
extract_source 'nexus-hilbert/templates/manager-configmap.yaml' "$tmp_dir/no-optional.yaml" "$tmp_dir/no-optional-manager-config.yaml"
grep -Fq '  NEXUS_HILBERT_PROM_ENABLED: "false"' "$tmp_dir/no-optional-manager-config.yaml"
! grep -q 'NEXUS_HILBERT_QDRANT_URL' "$tmp_dir/no-optional-manager-config.yaml"

# Disabling the bundled preview service removes its workload, proxy route, and
# CMDB default endpoints so an external preview service can be configured.
helm template no-kkfileview "$chart_package" "${common_args[@]}" \
  --set kkfileview.enabled=false >"$tmp_dir/no-kkfileview.yaml"
for source in kkfileview-deployment.yaml kkfileview-service.yaml kkfileview-ingress.yaml; do
  ! grep -q "# Source: nexus-hilbert/templates/${source}" "$tmp_dir/no-kkfileview.yaml"
done
extract_source 'nexus-hilbert/templates/web-configmap.yaml' "$tmp_dir/no-kkfileview.yaml" "$tmp_dir/no-kkfileview-web-config.yaml"
! grep -q 'kkfileview_backend' "$tmp_dir/no-kkfileview-web-config.yaml"
! grep -q 'location /file-preview/' "$tmp_dir/no-kkfileview-web-config.yaml"
! grep -q 'viewer.mjs' "$tmp_dir/no-kkfileview-web-config.yaml"
extract_source 'nexus-hilbert/templates/cmdb-deployment.yaml' "$tmp_dir/no-kkfileview.yaml" "$tmp_dir/no-kkfileview-cmdb.yaml"
! grep -q 'NEXUS_HILBERT_CMDB_FILE_PREVIEW_URL' "$tmp_dir/no-kkfileview-cmdb.yaml"
! grep -q 'NEXUS_HILBERT_CMDB_FILE_PREVIEW_INTERNAL_URL' "$tmp_dir/no-kkfileview-cmdb.yaml"

# Ingress, external tunnel Service, edge artifacts, and data-plane routes.
helm template exposed "$chart_package" "${common_args[@]}" \
  --set web.ingress.enabled=true \
  --set-string web.ingress.className=nginx \
  --set-string 'web.ingress.hosts[0].host=hilbert.example.com' \
  --set-string 'web.ingress.tls[0].secretName=hilbert-tls' \
  --set-string 'web.ingress.tls[0].hosts[0]=hilbert.example.com' \
  --set web.service.type=NodePort \
  --set frontier.tunnelService.enabled=true \
  --set frontier.tunnelService.type=NodePort \
  --set-string edgeArtifacts.existingClaim=edge-assets \
  --set-string config.ingest.logsUpstream=loki.monitoring.svc:3100 \
  --set-string config.ingest.tracesUpstream=otel.monitoring.svc:4318 \
  --set-string config.ingest.profilesUpstream=otel.monitoring.svc:4318 \
  >"$tmp_dir/exposed.yaml"
grep -q 'kind: Ingress' "$tmp_dir/exposed.yaml"
grep -Fq 'ingressClassName: nginx' "$tmp_dir/exposed.yaml"
grep -Fq 'host: "hilbert.example.com"' "$tmp_dir/exposed.yaml"
grep -Fq 'secretName: hilbert-tls' "$tmp_dir/exposed.yaml"
grep -Fq 'name: exposed-nexus-hilbert-frontier-tunnel' "$tmp_dir/exposed.yaml"
grep -Fq 'type: NodePort' "$tmp_dir/exposed.yaml"
grep -Fq 'claimName: edge-assets' "$tmp_dir/exposed.yaml"
extract_source 'nexus-hilbert/templates/web-configmap.yaml' "$tmp_dir/exposed.yaml" "$tmp_dir/exposed-web-config.yaml"
grep -Fq 'server loki.monitoring.svc:3100;' "$tmp_dir/exposed-web-config.yaml"
grep -Fq 'location = /loki/api/v1/push' "$tmp_dir/exposed-web-config.yaml"
grep -Fq 'location = /v1/traces' "$tmp_dir/exposed-web-config.yaml"
grep -Fq 'location = /v1development/profiles' "$tmp_dir/exposed-web-config.yaml"

# Names follow the standard release-prefixed fullname when the release name
# does not already contain the chart name.
helm template custom "$chart_package" "${common_args[@]}" >"$tmp_dir/custom.yaml"
grep -Fq 'name: custom-nexus-hilbert-manager' "$tmp_dir/custom.yaml"
grep -Fq 'name: custom-nexus-hilbert-secrets' "$tmp_dir/custom.yaml"
grep -Fq 'server custom-nexus-hilbert-cmdb:8082;' "$tmp_dir/custom.yaml"

# Ingress can be disabled explicitly and then disappears from the manifests.
helm template no-ingress "$chart_package" "${common_args[@]}" \
  --set web.ingress.enabled=false >"$tmp_dir/no-ingress.yaml"
! grep -q '# Source: nexus-hilbert/templates/web-ingress.yaml' "$tmp_dir/no-ingress.yaml"

# Static local PVs can be disabled on clusters with a dynamic provisioner.
helm template dynamic-storage "$chart_package" "${common_args[@]}" \
  --set storage.localPV.enabled=false >"$tmp_dir/dynamic-storage.yaml"
! grep -q '# Source: nexus-hilbert/templates/storage-pv.yaml' "$tmp_dir/dynamic-storage.yaml"

# namespaceOverride wins when a non-default namespace is desired.
helm template namespace-override "$chart_package" "${common_args[@]}" \
  --set-string namespaceOverride=custom-aiops >"$tmp_dir/namespace-override.yaml"
grep -Fq 'namespace: custom-aiops' "$tmp_dir/namespace-override.yaml"

# Invalid replicas and external database settings fail fast with actionable text.
expect_template_failure 'manager.replicas must be 1' \
  helm template invalid-replicas "$chart_package" "${common_args[@]}" --set manager.replicas=2
expect_template_failure 'database.host is required when mysql.enabled=false and secrets.databaseDSN is empty' \
  helm template invalid-db "$chart_package" "${common_args[@]}" --set mysql.enabled=false

echo "Nexus Hilbert cloud Helm chart validation passed"
