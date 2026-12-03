#!/usr/bin/env bash

set -euo pipefail

repo_root=$(cd -- "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

render_images() {
    local compose_file="$1" output="$2"
    VERSION=v9.9.9 \
    NEXUS_HILBERT_VERSION=v9.9.9 \
    MYSQL_ROOT_PASSWORD=ci-root \
    MYSQL_PASSWORD=ci-user \
    NEXUS_HILBERT_JWT_SECRET=ci-jwt-secret \
    NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET=ci-packet-parser-token-secret \
    GRAFANA_ADMIN_PASSWORD=ci-grafana \
    RUSTFS_SECRET_KEY=ci-rustfs \
        docker compose -f "$compose_file" config --images | sort -u >"$output"
}

render_images "$repo_root/deploy/install/docker-compose.yml" "$tmp_dir/install.actual"
cat >"$tmp_dir/install.expected" <<'EOF'
harbor.aiops.cgzair.com/nexus-hilbert/nexus-hilbert-cmdb:v9.9.9
harbor.aiops.cgzair.com/nexus-hilbert/nexus-hilbert-web:v9.9.9
harbor.aiops.cgzair.com/nexus-hilbert:v9.9.9
docker.cnb.cool/ongridio/ongrid/frontier:1.2.6
docker.cnb.cool/ongridio/ongrid/grafana-oss:11.1.4
docker.cnb.cool/ongridio/ongrid/loki:3.4.0
docker.cnb.cool/ongridio/ongrid/mysql:8.0
docker.cnb.cool/ongridio/ongrid/opentelemetry-collector-contrib:0.157.0
docker.cnb.cool/ongridio/ongrid/prometheus:v2.54.0
docker.cnb.cool/ongridio/ongrid/pyroscope:1.21.1
docker.cnb.cool/ongridio/ongrid/qdrant:v1.11.3
docker.cnb.cool/ongridio/ongrid/searxng:latest
docker.cnb.cool/ongridio/ongrid/tempo:2.10.0
docker.cnb.cool/ongridio/pcap-parser:v0.12.0@sha256:5b117be302e61cfa1a964ac8649580185cb41868369471001c10d372ac4e9b5a
harbor.it.cgzair.com/rustfs/rustfs:latest
wangbowen/kkfileview:5.1.0
alpine:3.20
EOF
sort -o "$tmp_dir/install.expected" "$tmp_dir/install.expected"
diff -u "$tmp_dir/install.expected" "$tmp_dir/install.actual"

render_images "$repo_root/deploy/docker-compose.yml" "$tmp_dir/dev.actual"
cat >"$tmp_dir/dev.expected" <<'EOF'
docker.cnb.cool/ongridio/ongrid/frontier:1.2.6
docker.cnb.cool/ongridio/ongrid/grafana-oss:11.1.4
docker.cnb.cool/ongridio/ongrid/loki:3.4.0
docker.cnb.cool/ongridio/ongrid/mysql:8.0
docker.cnb.cool/ongridio/ongrid/prometheus:v2.54.0
docker.cnb.cool/ongridio/ongrid/qdrant:v1.11.3
docker.cnb.cool/ongridio/ongrid/searxng:latest
docker.cnb.cool/ongridio/ongrid/tempo:2.10.0
grafana/pyroscope:1.21.1
harbor.it.cgzair.com/rustfs/rustfs:latest
nexus-hilbert-cmdb:v9.9.9
nexus-hilbert-web:v9.9.9
nexus-hilbert:v9.9.9
otel/opentelemetry-collector-contrib:0.157.0
wangbowen/kkfileview:5.1.0
alpine:3.20
EOF
sort -o "$tmp_dir/dev.expected" "$tmp_dir/dev.expected"
diff -u "$tmp_dir/dev.expected" "$tmp_dir/dev.actual"

printf 'verified CNB install images and pinned dev images\n'
