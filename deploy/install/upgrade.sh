#!/usr/bin/env bash
# nexus-hilbert upgrade.sh - in-place upgrade, preserves .env and data volume.
# Run from inside a freshly extracted newer tarball.

set -euo pipefail

SCRIPT_DIR=$(cd -- "$(dirname "${BASH_SOURCE[0]}")" && pwd)
cd "$SCRIPT_DIR"

if [[ -t 1 ]]; then
    C_RED=$'\033[0;31m'; C_GREEN=$'\033[0;32m'; C_YELLOW=$'\033[1;33m'
    C_CYAN=$'\033[0;36m'; C_BOLD=$'\033[1m'; C_RESET=$'\033[0m'
else
    C_RED=''; C_GREEN=''; C_YELLOW=''; C_CYAN=''; C_BOLD=''; C_RESET=''
fi

log_info()  { printf '%s[INFO]%s %s\n'  "$C_GREEN"  "$C_RESET" "$*"; }
log_warn()  { printf '%s[WARN]%s %s\n'  "$C_YELLOW" "$C_RESET" "$*"; }
log_error() { printf '%s[ERROR]%s %s\n' "$C_RED"    "$C_RESET" "$*" >&2; }

usage() {
    cat <<'EOF'
Usage: sudo ./upgrade.sh [options]

Options:
  --migrate-volumes       Copy legacy Docker named volumes into host bind mounts
  --no-migrate-volumes    Leave legacy named volumes untouched
  --repair-permissions    Recursively repair data ownership (slow; recovery only)
  -h, --help              Show this help
EOF
}

PUBLIC_URL_LIB="$SCRIPT_DIR/public-url.sh"
if [[ ! -r "$PUBLIC_URL_LIB" ]]; then
    log_error "upgrade package is missing public-url.sh"
    exit 1
fi
# shellcheck source=public-url.sh
source "$PUBLIC_URL_LIB"

DATA_PERMISSIONS_LIB="$SCRIPT_DIR/data-permissions.sh"
if [[ ! -r "$DATA_PERMISSIONS_LIB" ]]; then
    log_error "upgrade package is missing data-permissions.sh"
    exit 1
fi
# shellcheck source=data-permissions.sh
source "$DATA_PERMISSIONS_LIB"

PCAP_PARSER_AUTH_LIB="$SCRIPT_DIR/pcap-parser-auth.sh"
if [[ ! -r "$PCAP_PARSER_AUTH_LIB" ]]; then
    log_error "upgrade package is missing pcap-parser-auth.sh"
    exit 1
fi
# shellcheck source=pcap-parser-auth.sh
source "$PCAP_PARSER_AUTH_LIB"

generate_self_signed_tls_cert() {
    local cert_dir="$1"
    local cert_file="$cert_dir/tls.crt"
    local key_file="$cert_dir/tls.key"
    local openssl_conf openssl_output

    command -v openssl >/dev/null 2>&1 || {
        log_error "openssl not found; cannot generate self-signed cert"
        log_error "install openssl, or drop tls.crt + tls.key into $cert_dir/ and re-run"
        return 1
    }

    openssl_conf=$(mktemp "${TMPDIR:-/tmp}/nexus-hilbert-openssl.XXXXXX.cnf") || {
        log_error "failed to create temporary OpenSSL config"
        return 1
    }
    cat >"$openssl_conf" <<'EOF'
[req]
distinguished_name = dn
prompt = no
x509_extensions = v3_req

[dn]
CN = nexus-hilbert

[v3_req]
subjectAltName = DNS:nexus-hilbert,DNS:localhost,IP:127.0.0.1
EOF

    if ! openssl_output=$(openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
        -keyout "$key_file" \
        -out "$cert_file" \
        -config "$openssl_conf" \
        -extensions v3_req 2>&1); then
        log_error "failed to generate self-signed TLS cert using $(openssl version 2>/dev/null || printf 'openssl')"
        [[ -z "$openssl_output" ]] || printf '%s\n' "$openssl_output" >&2
        rm -f "$openssl_conf" "$cert_file" "$key_file"
        return 1
    fi

    rm -f "$openssl_conf"
    chmod 600 "$key_file"
    chmod 644 "$cert_file"
}

docker_supports_host_gateway() {
    local version major minor
    version=$(docker version --format '{{.Server.Version}}' 2>/dev/null || true)
    version=${version%%-*}
    version=${version%%+*}
    IFS=. read -r major minor _ <<<"$version"

    [[ "$major" =~ ^[0-9]+$ && "$minor" =~ ^[0-9]+$ ]] || return 1
    (( major > 20 || (major == 20 && minor >= 10) ))
}

detect_docker_bridge_gateway() {
    local gateway
    gateway=$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}' 2>/dev/null | head -n 1 || true)
    if [[ -z "$gateway" ]] && command -v ip >/dev/null 2>&1; then
        gateway=$(ip -4 addr show docker0 2>/dev/null | sed -n -E 's/.*inet ([0-9.]+)\/.*/\1/p' | head -n 1 || true)
    fi
    printf '%s' "$gateway"
}

set_env_value() {
    local key="$1" value="$2" esc
    esc=$(printf '%s' "$value" | sed -e 's/[\\|&]/\\&/g')
    if grep -qE "^${key}=" "$ENV_FILE"; then
        sed -i.bak -E "s|^${key}=.*|${key}=${esc}|" "$ENV_FILE"
        rm -f "${ENV_FILE}.bak"
    else
        printf '%s=%s\n' "$key" "$value" >> "$ENV_FILE"
    fi
}

ensure_pcap_parser_upgrade_env() {
    local parser_image token

    parser_image=$(grep -E '^NEXUS_HILBERT_PCAP_PARSER_IMAGE=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    if [[ -z "$parser_image" ]]; then
        set_env_value NEXUS_HILBERT_PCAP_PARSER_IMAGE 'harbor.aiops.cgzair.com/aiopsnexusnova/pcap-parser:v0.12.0@sha256:5b117be302e61cfa1a964ac8649580185cb41868369471001c10d372ac4e9b5a'
        log_info "backfilled NEXUS_HILBERT_PCAP_PARSER_IMAGE"
    fi

    token=$(grep -E '^NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    if [[ -z "$token" ]]; then
        token=$(openssl rand -base64 48 | tr -d '=+/\n' | cut -c1-64) || {
            log_error "could not generate NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET"
            return 1
        }
        [[ -n "$token" ]] || {
            log_error "generated an empty NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET"
            return 1
        }
        set_env_value NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET "$token"
        log_info "backfilled NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET"
    fi
}

ensure_file_services_upgrade_env() {
    local secret
    secret=$(grep -E '^RUSTFS_SECRET_KEY=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    if [[ -z "$secret" ]]; then
        secret=$(openssl rand -base64 48 | tr -d '=+/\n' | cut -c1-32) || {
            log_error "could not generate RUSTFS_SECRET_KEY"
            return 1
        }
        set_env_value RUSTFS_SECRET_KEY "$secret"
        log_info "backfilled RUSTFS_SECRET_KEY"
    fi
}

host_from_url() {
    local url="$1" hostport host
    hostport="${url#*://}"
    hostport="${hostport%%/*}"
    if [[ "$hostport" == \[*\]* ]]; then
        host="${hostport%%]*}"
        host="${host}]"
    else
        host="${hostport%%:*}"
    fi
    printf '%s' "$host"
}

ensure_tunnel_addr_env() {
    local configured public_url tunnel_port host
    configured=$(grep -E '^NEXUS_HILBERT_TUNNEL_ADDR=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    if [[ -n "$configured" ]]; then
        return
    fi
    public_url=$(grep -E '^NEXUS_HILBERT_PUBLIC_URL=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    tunnel_port=$(grep -E '^NEXUS_HILBERT_TUNNEL_PORT=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    : "${tunnel_port:=40012}"
    host=$(host_from_url "$public_url")
    if [[ -n "$host" ]]; then
        set_env_value NEXUS_HILBERT_TUNNEL_ADDR "${host}:${tunnel_port}"
        log_info "NEXUS_HILBERT_TUNNEL_ADDR=${host}:${tunnel_port}"
    fi
}

ensure_host_gateway_env() {
    local configured gateway
    configured=$(grep -E '^NEXUS_HILBERT_HOST_GATEWAY=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    if [[ -n "$configured" && "$configured" != "host-gateway" ]]; then
        log_info "NEXUS_HILBERT_HOST_GATEWAY=${configured} (from .env)"
        return
    fi

    if docker_supports_host_gateway; then
        return
    fi

    gateway=$(detect_docker_bridge_gateway)
    if [[ -z "$gateway" ]]; then
        log_error "docker daemon does not support host-gateway and docker bridge gateway could not be detected"
        log_error "set NEXUS_HILBERT_HOST_GATEWAY=<docker0 gateway IP> in ${ENV_FILE}, then re-run sudo ./upgrade.sh"
        return 1
    fi

    set_env_value NEXUS_HILBERT_HOST_GATEWAY "$gateway"
    log_warn "docker daemon does not support host-gateway; using NEXUS_HILBERT_HOST_GATEWAY=${gateway}"
}

preflight_runtime_images() {
    local compose_file="$SCRIPT_DIR/docker-compose.yml"
    [[ -f "$compose_file" ]] || {
        log_error "upgrade package is missing docker-compose.yml"
        return 1
    }

    local grafana_password images image
    local compose_args=(--project-directory "$INSTALL_DIR" -f "$compose_file")
    if [[ -f "$INSTALL_DIR/docker-compose.override.yml" ]]; then
        compose_args+=(-f "$INSTALL_DIR/docker-compose.override.yml")
    fi
    grafana_password=$(grep -E '^GRAFANA_ADMIN_PASSWORD=' "$ENV_FILE" 2>/dev/null | cut -d= -f2- || true)
    : "${grafana_password:=preflight-only}"
    if ! images=$(NEXUS_HILBERT_VERSION="$NEW_VERSION" GRAFANA_ADMIN_PASSWORD="$grafana_password" \
        docker compose "${compose_args[@]}" --env-file "$ENV_FILE" config --images | sort -u); then
        log_error "new docker-compose.yml is invalid with the existing .env"
        return 1
    fi

    while IFS= read -r image; do
        [[ -n "$image" ]] || continue
        log_info "pulling required runtime image before stopping the old stack: $image"
        if ! docker pull "$image"; then
            log_error "required runtime image is unavailable: $image"
            log_error "the existing stack was not stopped; fix registry access and retry"
            return 1
        fi
    done <<<"$images"
}

EDGE_STAGE_DIR=""
EDGE_BACKUP_DIR=""
EDGE_SWAP_COMPLETE=0
prepare_edge_assets() {
    local source_dir="$SCRIPT_DIR/edge" target deps_tag resolved_targets resolved_windows_targets
    local edge_targets=() linux_targets=() windows_targets=()
    [[ -d "$source_dir" ]] || return 0

    EDGE_STAGE_DIR=$(mktemp -d "$INSTALL_DIR/.edge-stage.XXXXXX")
    if ! chmod 0755 "$EDGE_STAGE_DIR"; then
        log_error "could not make the prepared Edge directory readable by Manager and nginx containers"
        return 1
    fi
    nexus_hilbert_with_shared_asset_umask cp -rf "$source_dir/." "$EDGE_STAGE_DIR/"
    # This only reaches the *.sh that exist right now. The tarball, its .sha256
    # and the .ref files are written further below by fetch-edge-assets.sh and
    # build-edge-bundle.sh, which is why those need the relaxed umask rather
    # than a chmod here.
    find "$EDGE_STAGE_DIR" -maxdepth 1 -name '*.sh' -exec chmod 755 {} \;
    [[ -r "$EDGE_STAGE_DIR/edge-assets-lib.sh" ]] || {
        log_error "package is missing edge/edge-assets-lib.sh"
        return 1
    }
    # shellcheck source=deploy/install/edge/edge-assets-lib.sh
    source "$EDGE_STAGE_DIR/edge-assets-lib.sh"
    if ! resolved_targets=$(nexus_hilbert_resolve_edge_targets \
        "${NEXUS_HILBERT_EDGE_TARGETS:-}" \
        "$EDGE_STAGE_DIR/edge-artifacts.env" \
        "$INSTALL_DIR/edge/edge-artifacts.env" \
        "$INSTALL_DIR/edge"); then
        log_error "cannot resolve Edge target; supported hosts are x86_64/amd64 and aarch64/arm64, and NEXUS_HILBERT_EDGE_TARGETS accepts linux-amd64 linux-arm64; NEXUS_HILBERT_WINDOWS_EDGE_TARGETS accepts windows-amd64"
        return 1
    fi
    read -r -a edge_targets <<<"$resolved_targets"

    # Windows artifacts live under edge/windows/ and are never part of the
    # Linux upgrade bundle. Resolve the selection separately so an explicit
    # empty value can keep older installs Linux-only.
    if ! resolved_windows_targets=$(nexus_hilbert_resolve_windows_edge_targets \
        "${NEXUS_HILBERT_WINDOWS_EDGE_TARGETS+1}" \
        "${NEXUS_HILBERT_WINDOWS_EDGE_TARGETS:-}" \
        "$INSTALL_DIR/.env" \
        "$EDGE_STAGE_DIR/edge-artifacts.env" \
        "$INSTALL_DIR/edge/edge-artifacts.env" \
        "$SCRIPT_DIR/.env.example"); then
        log_error "cannot resolve Windows Edge target; NEXUS_HILBERT_WINDOWS_EDGE_TARGETS accepts windows-amd64"
        return 1
    fi
    windows_targets=()
    if [[ -n "$resolved_windows_targets" ]]; then
        read -r -a windows_targets <<<"$resolved_windows_targets"
    fi
    # A legacy NEXUS_HILBERT_EDGE_TARGETS may still list windows-amd64; route it away
    # from the bundle loop instead of failing the Linux build.
    for target in "${edge_targets[@]}"; do
        case "$target" in
            windows-amd64)
                case " ${windows_targets[*]:-} " in
                    *" windows-amd64 "*) ;;
                    *) windows_targets+=(windows-amd64) ;;
                esac
                ;;
            *) linux_targets+=("$target") ;;
        esac
    done

    local embedded=0
    if compgen -G "$EDGE_STAGE_DIR/nexus-hilbert-edge-linux-*" >/dev/null \
        || compgen -G "$EDGE_STAGE_DIR/ongrid-edge-linux-*" >/dev/null; then
        embedded=1
    fi
    if (( embedded == 0 )); then
        [[ -x "$EDGE_STAGE_DIR/fetch-edge-assets.sh" ]] || {
            log_error "thin package is missing edge/fetch-edge-assets.sh"
            return 1
        }
        log_info "prefetching checksum-verified Edge assets for $resolved_targets before stopping the old stack"
        nexus_hilbert_with_shared_asset_umask "$EDGE_STAGE_DIR/fetch-edge-assets.sh" \
            "$EDGE_STAGE_DIR" "$NEW_VERSION" \
            ${linux_targets[@]+"${linux_targets[@]}"} \
            ${windows_targets[@]+"${windows_targets[@]}"}
    else
        log_info "using complete Edge binaries embedded for $resolved_targets"
        nexus_hilbert_validate_embedded_edge_assets "$EDGE_STAGE_DIR" "${linux_targets[*]}" || return 1
        if (( ${#windows_targets[@]} > 0 )) && [[ -d "$EDGE_STAGE_DIR/windows" ]]; then
            nexus_hilbert_validate_embedded_edge_assets "$EDGE_STAGE_DIR" "${windows_targets[*]}" || return 1
        fi
    fi

    deps_tag=$(nexus_hilbert_edge_config_value "$EDGE_STAGE_DIR/edge-artifacts.env" \
        NEXUS_HILBERT_EDGE_DEPS_TAG 2>/dev/null || true)
    nexus_hilbert_write_edge_artifact_config "$EDGE_STAGE_DIR/edge-artifacts.env" \
        "$deps_tag" "${linux_targets[*]}" "${windows_targets[*]}"
    for target in ${linux_targets[@]+"${linux_targets[@]}"}; do
        nexus_hilbert_with_shared_asset_umask "$EDGE_STAGE_DIR/build-edge-bundle.sh" \
            "$EDGE_STAGE_DIR" "$NEW_VERSION" "$target"
    done
    # A Linux-only upgrade must not delete Windows installers that the Manager
    # already serves.
    nexus_hilbert_preserve_windows_edge_assets "$EDGE_STAGE_DIR" "$INSTALL_DIR/edge" || return 1
}

on_upgrade_error() {
    local exit_code=$? line=$1
    if [[ -n "${EDGE_STAGE_DIR:-}" && -d "${EDGE_STAGE_DIR:-}" ]]; then
        rm -rf "$EDGE_STAGE_DIR"
    fi
    if [[ "${EDGE_SWAP_COMPLETE:-0}" == 1 && -n "${EDGE_BACKUP_DIR:-}" ]]; then
        if nexus_hilbert_restore_edge_directory "$INSTALL_DIR" "$EDGE_BACKUP_DIR"; then
            EDGE_BACKUP_DIR=""
            EDGE_SWAP_COMPLETE=0
        else
            log_error "automatic Edge rollback failed; previous assets remain under $EDGE_BACKUP_DIR"
        fi
    fi
    log_error "upgrade failed at line $line (exit $exit_code)"
}
trap 'on_upgrade_error $LINENO' ERR

# The ERR trap above does not fire on `exit 1` or on SIGINT / SIGTERM. There are
# five explicit `exit 1` paths between staging the Edge assets and the atomic
# swap, all of them after the full bundle has been downloaded, so those leaked a
# ~178 MB tree per attempt. The later `trap - ERR` only clears ERR, leaving this
# EXIT trap in place; by then EDGE_STAGE_DIR is empty and this is a no-op.
cleanup_edge_stage() {
    if [[ -n "${EDGE_STAGE_DIR:-}" && -d "${EDGE_STAGE_DIR:-}" ]]; then
        rm -rf "$EDGE_STAGE_DIR"
    fi
    return 0
}
trap cleanup_edge_stage EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

UPGRADE_ARGS=("$@")
MIGRATE_VOLUMES="${MIGRATE_VOLUMES:-}"
NO_MIGRATE_VOLUMES="${NO_MIGRATE_VOLUMES:-}"
REPAIR_PERMISSIONS_RAW="${REPAIR_PERMISSIONS:-}"
while (( $# > 0 )); do
    case "$1" in
        --migrate-volumes) MIGRATE_VOLUMES=1 ;;
        --no-migrate-volumes) NO_MIGRATE_VOLUMES=1 ;;
        --repair-permissions) REPAIR_PERMISSIONS_RAW=1 ;;
        -h|--help) usage; exit 0 ;;
        *) log_error "unknown flag: $1"; usage; exit 2 ;;
    esac
    shift
done
if ! REPAIR_PERMISSIONS=$(nexus_hilbert_normalize_boolean "$REPAIR_PERMISSIONS_RAW"); then
    log_error "invalid REPAIR_PERMISSIONS value: ${REPAIR_PERMISSIONS_RAW}"
    log_error "expected one of: 1/true/yes/on or 0/false/no/off"
    exit 2
fi
if [[ -n "$MIGRATE_VOLUMES" && -n "$NO_MIGRATE_VOLUMES" ]]; then
    log_error "--migrate-volumes and --no-migrate-volumes are mutually exclusive"
    exit 2
fi

if [[ $EUID -ne 0 ]]; then
    log_warn "not running as root; re-executing via sudo"
    exec sudo -E bash "$0" "${UPGRADE_ARGS[@]}"
fi

command -v docker >/dev/null 2>&1 || { log_error "docker CLI not found"; exit 1; }
docker info >/dev/null 2>&1 || { log_error "docker daemon not reachable"; exit 1; }
docker compose version >/dev/null 2>&1 || { log_error "docker compose v2 required"; exit 1; }

INSTALL_DIR="${NEXUS_HILBERT_INSTALL_DIR:-/opt/nexus-hilbert}"
if [[ ! -d "$INSTALL_DIR" && -d /opt/ongrid ]]; then
    INSTALL_DIR=/opt/ongrid
    log_warn "using legacy install dir /opt/ongrid"
fi
ENV_FILE="$INSTALL_DIR/.env"
# shellcheck source=env-compat.sh
source "$SCRIPT_DIR/env-compat.sh"

MYSQL_MIGRATE_LIB="$SCRIPT_DIR/mysql-migrate.sh"
if [[ ! -r "$MYSQL_MIGRATE_LIB" ]]; then
    log_error "upgrade package is missing mysql-migrate.sh"
    exit 1
fi
# shellcheck source=mysql-migrate.sh
source "$MYSQL_MIGRATE_LIB"
migrate_legacy_env_keys "$ENV_FILE"

if [[ ! -f "$ENV_FILE" ]]; then
    log_error "no existing install found at $INSTALL_DIR/.env"
    log_error "run install.sh for a fresh install, not upgrade.sh"
    exit 1
fi

log_info "upgrading Nexus Hilbert at $INSTALL_DIR"
# Symmetry with install.sh: an install created under a restrictive umask keeps a
# 0750/0700 install dir, which blocks non-root tooling on the host. Doing it here
# means the old stack is still running if it fails. The stale-staging prune
# reclaims trees left by earlier interrupted upgrades.
chmod 755 "$INSTALL_DIR"
nexus_hilbert_prune_stale_edge_staging "$INSTALL_DIR"

# Determine new version from tarball.
NEW_VERSION=""
if [[ -f "$SCRIPT_DIR/VERSION" ]]; then
    NEW_VERSION=$(tr -d '[:space:]' < "$SCRIPT_DIR/VERSION" || true)
fi
if [[ -z "$NEW_VERSION" ]]; then
    NEW_VERSION=$(grep -E '^NEXUS_HILBERT_VERSION=' "$SCRIPT_DIR/.env.example" | cut -d= -f2- | tr -d '[:space:]' || true)
fi
[[ -n "$NEW_VERSION" ]] || { log_error "cannot determine new version"; exit 1; }
log_info "new version: ${NEW_VERSION}"
MIGRATION_HELPER_IMAGE="harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:${NEW_VERSION}"

OLD_VERSION=$(grep -E '^NEXUS_HILBERT_VERSION=' "$ENV_FILE" | cut -d= -f2- | tr -d '[:space:]' || true)
log_info "old version: ${OLD_VERSION:-unknown}"

# Reject malformed values before pulling images or stopping the current stack.
# Empty remains supported for legacy installs that intentionally disable the
# data plane; install.sh always writes a non-empty value for new installs.
CONFIGURED_PUBLIC_URL=$(grep -E '^NEXUS_HILBERT_PUBLIC_URL=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
if [[ -n "$CONFIGURED_PUBLIC_URL" ]] && ! nexus_hilbert_is_valid_public_url "$CONFIGURED_PUBLIC_URL"; then
    log_error "invalid NEXUS_HILBERT_PUBLIC_URL in ${ENV_FILE}; expected http(s)://host[:port]"
    log_error "correct it before retrying; the existing stack was not stopped"
    exit 1
fi

# Older installations predate the private pcap-parser service. Add its required
# Compose inputs before rendering or pulling the new stack so a missing value
# cannot take the running version down during an upgrade.
ensure_pcap_parser_upgrade_env
ensure_file_services_upgrade_env

# Download, extract, and checksum the Edge payload while the current service is
# still online. A network, architecture, or checksum failure therefore leaves
# both the running stack and the currently served /edge directory untouched.
prepare_edge_assets

# Validate the new Compose model and pull every exact image before stopping the
# existing stack. Registry or manifest failures therefore leave the old version
# running untouched.
preflight_runtime_images

# ---------- host data dirs (bind-mount targets) ----------
# Prepare mount-point directories while the current stack is still available.
# This is deliberately non-recursive: existing descendants were written by the
# same container UIDs, while walking large Loki/Tempo trees can take minutes.
NEXUS_HILBERT_DATA_DIR="${NEXUS_HILBERT_DATA_DIR:-/var/lib/nexus-hilbert}"
NEXUS_HILBERT_LOG_DIR="${NEXUS_HILBERT_LOG_DIR:-/var/log/nexus-hilbert}"
log_info "data dir: $NEXUS_HILBERT_DATA_DIR  (override via NEXUS_HILBERT_DATA_DIR)"
log_info "log dir:  $NEXUS_HILBERT_LOG_DIR  (override via NEXUS_HILBERT_LOG_DIR)"
if ! nexus_hilbert_prepare_data_directories "$NEXUS_HILBERT_DATA_DIR" "$NEXUS_HILBERT_LOG_DIR"; then
    log_error "data directory permissions are not usable; the existing stack was not stopped"
    exit 1
fi
if ! nexus_hilbert_prepare_pcap_parser_auth "$NEXUS_HILBERT_DATA_DIR"; then
    log_error "pcap-parser request signing material is not usable; the existing stack was not stopped"
    exit 1
fi

# Detect legacy docker named volumes from pre-bind-mount installs. If
# any are still around, the new compose would start with empty bind
# mounts — operator would see "fresh install" symptoms (no devices, no
# alert history, no Grafana dashboards) and the live data would sit
# orphaned in /var/lib/docker/volumes/. Refuse to bring the stack up
# unless --migrate-volumes was passed (auto-copies) OR --no-migrate-volumes
# (operator promises to migrate manually per README "数据卷迁移").
# IMPORTANT: docker-compose prefixes named volumes with the project name
# (default = install-dir basename, i.e. "ongrid" → real volume names look
# like nexus_hilbert_qdrant_data). The pre-v0.7.45 compose declared bare names
# (qdrant_data) which compose then prefixed; older installs that started
# with `docker compose` at /opt/nexus-hilbert/ end up with nexus_hilbert_<name>_data.
# We list both forms — first hit wins per dst. The 2026-05-19 test-env
# migration lost 521MB of mysql + 121MB of qdrant (knowledge base) +
# 547MB of prometheus TSDB because v0.7.45's upgrade.sh only looked at
# the bare names. Don't repeat that.
declare -A LEGACY_VOL_TO_DST=(
    [nexus_hilbert_ongrid_mysql_data]="$NEXUS_HILBERT_DATA_DIR/mysql"
    [nexus_hilbert_mysql_data]="$NEXUS_HILBERT_DATA_DIR/mysql"
    [mysql_data]="$NEXUS_HILBERT_DATA_DIR/mysql"
    [nexus_hilbert_prometheus_data]="$NEXUS_HILBERT_DATA_DIR/prometheus"
    [prometheus_data]="$NEXUS_HILBERT_DATA_DIR/prometheus"
    [nexus_hilbert_loki_data]="$NEXUS_HILBERT_DATA_DIR/loki"
    [loki_data]="$NEXUS_HILBERT_DATA_DIR/loki"
    [nexus_hilbert_tempo_data]="$NEXUS_HILBERT_DATA_DIR/tempo"
    [tempo_data]="$NEXUS_HILBERT_DATA_DIR/tempo"
    [nexus_hilbert_qdrant_data]="$NEXUS_HILBERT_DATA_DIR/qdrant"
    [qdrant_data]="$NEXUS_HILBERT_DATA_DIR/qdrant"
    [nexus_hilbert_grafana_data]="$NEXUS_HILBERT_DATA_DIR/grafana"
    [grafana_data]="$NEXUS_HILBERT_DATA_DIR/grafana"
    [nexus_hilbert_ongrid_logs]="$NEXUS_HILBERT_LOG_DIR"
    [nexus_hilbert_logs]="$NEXUS_HILBERT_LOG_DIR"
)
LEGACY_FOUND=()
for v in "${!LEGACY_VOL_TO_DST[@]}"; do
    if docker volume inspect "$v" >/dev/null 2>&1; then
        LEGACY_FOUND+=("$v")
    fi
done

if (( ${#LEGACY_FOUND[@]} > 0 )) && [[ -z "$MIGRATE_VOLUMES" && -z "$NO_MIGRATE_VOLUMES" ]]; then
    log_error "legacy docker named volumes detected: ${LEGACY_FOUND[*]}"
    log_error "v0.7.45+ uses host bind mounts. Pick one:"
    log_error "  - re-run with --migrate-volumes to auto-copy data into $NEXUS_HILBERT_DATA_DIR"
    log_error "  - re-run with --no-migrate-volumes if you'll migrate by hand (see README '数据卷迁移')"
    log_error "the existing stack was not stopped"
    exit 1
fi

if (( REPAIR_PERMISSIONS == 1 )); then
    log_warn "recursive permission repair requested; large data directories may take a long time"
fi

# All failure-prone validation above runs while the old stack remains online.
# Stop only when migration/repair decisions are complete. No explicit -f so an
# operator's docker-compose.override.yml continues to auto-load.
log_info "stopping stack"
if ! (
    cd "$INSTALL_DIR"
    docker compose --env-file .env down
); then
    log_error "failed to stop the existing stack"
    if ! nexus_hilbert_restore_existing_stack "$INSTALL_DIR"; then
        log_error "automatic recovery failed"
    fi
    exit 1
fi

# Embedding model cache (ADR-027 Phase-2). Only a newly staged, bounded model
# tree is recursively chowned; accumulated service data is never traversed here.
if [[ -d "$SCRIPT_DIR/embeddings/fast-bge-small-zh-v1.5" ]]; then
    target="$NEXUS_HILBERT_DATA_DIR/embeddings/fast-bge-small-zh-v1.5"
    if [[ ! -f "$target/model_optimized.onnx" ]]; then
        log_info "staging bundled embedding model → $target"
        mkdir -p "$target"
        cp -rf "$SCRIPT_DIR/embeddings/fast-bge-small-zh-v1.5/." "$target/"
        chown -R 65532:65532 "$target"
    fi
fi

if (( ${#LEGACY_FOUND[@]} > 0 )); then
    if [[ -n "$MIGRATE_VOLUMES" ]]; then
        log_warn "migrating legacy named volumes to $NEXUS_HILBERT_DATA_DIR (this can take minutes for large TSDBs)"
        # Prefer the larger legacy volume when multiple candidates map to
        # the same dst (e.g. an old `nexus_hilbert_mysql_data` orphan AND the
        # active `nexus_hilbert_ongrid_mysql_data` both claim /var/lib/nexus-hilbert/mysql).
        # Picking by size is a heuristic but matches real-world usage —
        # the active volume is always the biggest.
        declare -A SIZE_BY_DST=()
        declare -A SRC_BY_DST=()
        for v in "${LEGACY_FOUND[@]}"; do
            d="${LEGACY_VOL_TO_DST[$v]}"
            sz=$(docker run --rm --user 0 --entrypoint sh \
                -v "$v":/d:ro "$MIGRATION_HELPER_IMAGE" \
                -c 'du -sb /d' 2>/dev/null | cut -f1)
            sz=${sz:-0}
            if [[ -z "${SIZE_BY_DST[$d]:-}" ]] || (( sz > ${SIZE_BY_DST[$d]} )); then
                SIZE_BY_DST[$d]=$sz
                SRC_BY_DST[$d]=$v
            fi
        done
        for dst in "${!SRC_BY_DST[@]}"; do
            v="${SRC_BY_DST[$dst]}"
            log_info "  $v (${SIZE_BY_DST[$dst]} bytes) → $dst"
            # The already-pulled manager image supplies cp/du, so volume
            # migration does not depend on an extra helper image. Skip if dst non-empty —
            # operator probably ran migration before; don't clobber.
            if [[ -n "$(ls -A "$dst" 2>/dev/null)" ]]; then
                log_warn "  $dst already populated; skipping ($v left intact for operator review)"
                continue
            fi
            docker run --rm --user 0 --entrypoint sh \
                -v "$v":/src:ro \
                -v "$dst":/dst \
                "$MIGRATION_HELPER_IMAGE" -c 'cp -a /src/. /dst/'
        done
        log_info "migration complete — legacy volumes preserved; remove with: docker volume rm ${LEGACY_FOUND[*]}"
    elif [[ -n "$NO_MIGRATE_VOLUMES" ]]; then
        log_warn "legacy volumes left as-is (--no-migrate-volumes): ${LEGACY_FOUND[*]}"
        log_warn "new stack will start with empty data; you MUST migrate manually before users see it"
    fi
fi

# cp -a may reapply source-directory metadata during a legacy migration, so
# reassert only the mount-point owners in constant time. Full-tree repair is an
# explicit recovery action and never part of a normal upgrade.
if ! nexus_hilbert_prepare_data_directories_or_restore \
    "$NEXUS_HILBERT_DATA_DIR" "$NEXUS_HILBERT_LOG_DIR" "$INSTALL_DIR"; then
    exit 1
fi
if (( REPAIR_PERMISSIONS == 1 )); then
    log_warn "repairing data ownership recursively"
fi
if ! nexus_hilbert_repair_data_permissions_or_restore \
    "$REPAIR_PERMISSIONS" "$NEXUS_HILBERT_DATA_DIR" "$INSTALL_DIR"; then
    exit 1
fi

export NEXUS_HILBERT_DATA_DIR NEXUS_HILBERT_LOG_DIR

# Overwrite shipped assets. Do NOT touch .env or certs/.
log_info "copying new docker-compose.yml / frontier.yaml / nginx.conf / prometheus / edge / VERSION"
cp -f "$SCRIPT_DIR/docker-compose.yml" "$INSTALL_DIR/docker-compose.yml"
if [[ -f "$SCRIPT_DIR/frontier.yaml" ]]; then
    cp -f "$SCRIPT_DIR/frontier.yaml" "$INSTALL_DIR/frontier.yaml"
fi
# nginx.conf is refreshed; certs/ is intentionally NOT touched so operator's
# real cert (if any) survives the upgrade (ADR-008). If certs/ is empty
# (first upgrade onto a pre-nginx install), generate a self-signed cert.
if [[ -f "$SCRIPT_DIR/nginx.conf" ]]; then
    cp -f "$SCRIPT_DIR/nginx.conf" "$INSTALL_DIR/nginx.conf"
fi
mkdir -p "$INSTALL_DIR/certs"
chmod 700 "$INSTALL_DIR/certs"
if [[ ! -f "$INSTALL_DIR/certs/tls.crt" || ! -f "$INSTALL_DIR/certs/tls.key" ]]; then
    log_info "no TLS cert under $INSTALL_DIR/certs; generating self-signed (365d, CN=nexus-hilbert)"
    generate_self_signed_tls_cert "$INSTALL_DIR/certs"
    log_warn "self-signed cert: replace with real one in $INSTALL_DIR/certs/ later"
fi
if [[ -f "$SCRIPT_DIR/VERSION" ]]; then
    cp -f "$SCRIPT_DIR/VERSION" "$INSTALL_DIR/VERSION"
fi
# ADR-012: Loki single-node config. Bind-mounted by the loki container.
if [[ -f "$SCRIPT_DIR/loki-config.yaml" ]]; then
    cp -f "$SCRIPT_DIR/loki-config.yaml" "$INSTALL_DIR/loki-config.yaml"
fi
# ADR-013: Tempo single-node config. Bind-mounted by the tempo container.
if [[ -f "$SCRIPT_DIR/tempo-config.yaml" ]]; then
    cp -f "$SCRIPT_DIR/tempo-config.yaml" "$INSTALL_DIR/tempo-config.yaml"
fi
for cfg in profiles-gateway.yaml pyroscope-config.yaml; do
    if [[ -f "$SCRIPT_DIR/$cfg" ]]; then
        cp -f "$SCRIPT_DIR/$cfg" "$INSTALL_DIR/$cfg"
    fi
done
# searxng/settings.yml — bind-mounted into searxng container. Refresh on
# every upgrade so any config tweak (rate limiter / engines) ships with
# the new version.
if [[ -d "$SCRIPT_DIR/searxng" ]]; then
    mkdir -p "$INSTALL_DIR/searxng"
    cp -rf "$SCRIPT_DIR/searxng/." "$INSTALL_DIR/searxng/"
fi
# ADR-009: refresh the flat prometheus.yml that the post-ADR-009 compose
# bind-mounts. The legacy prometheus/ subdir is still mirrored for older
# installs that did not migrate yet.
if [[ -f "$SCRIPT_DIR/prometheus.yml" ]]; then
    cp -f "$SCRIPT_DIR/prometheus.yml" "$INSTALL_DIR/prometheus.yml"
fi
# ADR-026 self-obs alert rules — refreshed every upgrade alongside prometheus.yml.
if [[ -f "$SCRIPT_DIR/prometheus-rules.yml" ]]; then
    cp -f "$SCRIPT_DIR/prometheus-rules.yml" "$INSTALL_DIR/prometheus-rules.yml"
fi
if [[ -d "$SCRIPT_DIR/prometheus" ]]; then
    rm -rf "$INSTALL_DIR/prometheus"
    mkdir -p "$INSTALL_DIR/prometheus"
    cp -rf "$SCRIPT_DIR/prometheus/." "$INSTALL_DIR/prometheus/"
fi
if [[ -d "$SCRIPT_DIR/grafana" ]]; then
    rm -rf "$INSTALL_DIR/grafana"
    mkdir -p "$INSTALL_DIR/grafana"
    cp -rf "$SCRIPT_DIR/grafana/." "$INSTALL_DIR/grafana/"
fi
if [[ -n "$EDGE_STAGE_DIR" ]]; then
    if [[ -d "$INSTALL_DIR/edge" ]]; then
        EDGE_BACKUP_DIR=$(mktemp -d "$INSTALL_DIR/.edge-backup.XXXXXX")
        mv "$INSTALL_DIR/edge" "$EDGE_BACKUP_DIR/edge"
        EDGE_SWAP_COMPLETE=1
    fi
    if ! mv "$EDGE_STAGE_DIR" "$INSTALL_DIR/edge"; then
        if [[ "$EDGE_SWAP_COMPLETE" == 1 ]]; then
            if nexus_hilbert_restore_edge_directory "$INSTALL_DIR" "$EDGE_BACKUP_DIR"; then
                EDGE_BACKUP_DIR=""
                EDGE_SWAP_COMPLETE=0
            else
                log_error "previous Edge assets remain under $EDGE_BACKUP_DIR"
            fi
        fi
        log_error "could not atomically install the prepared Edge assets"
        exit 1
    fi
    EDGE_STAGE_DIR=""
fi

# Bump NEXUS_HILBERT_VERSION in .env only.
sed -i.bak -E "s|^NEXUS_HILBERT_VERSION=.*|NEXUS_HILBERT_VERSION=${NEW_VERSION}|" "$ENV_FILE"
rm -f "${ENV_FILE}.bak"

# Backfill new required keys that older .env files predate. New compose
# stanzas may use `${VAR:?...}` to force a value; without this, `compose
# up` after upgrade hard-fails. Each block: detect missing, gen+append.
backfill_secret() {
    local key="$1" len="${2:-24}"
    if ! grep -qE "^${key}=" "$ENV_FILE"; then
        local v
        v=$(openssl rand -base64 48 | tr -d '=+/\n' | cut -c1-"$len" || true)
        printf '%s=%s\n' "$key" "$v" >> "$ENV_FILE"
        log_info "backfilled ${key}"
    fi
}
backfill_plain() {
    local key="$1" val="$2"
    if ! grep -qE "^${key}=" "$ENV_FILE"; then
        printf '%s=%s\n' "$key" "$val" >> "$ENV_FILE"
        log_info "backfilled ${key}=${val}"
    fi
}
# v0.7.20+: Grafana admin pin needed for SA token bootstrap.
backfill_plain  GRAFANA_ADMIN_USER     admin
backfill_secret GRAFANA_ADMIN_PASSWORD 20
ensure_tunnel_addr_env
ensure_host_gateway_env

chmod 600 "$ENV_FILE"

# Refreshed assets are all in place. This is the step that actually repairs an
# existing install: `cp -f` leaves the mode of an existing destination alone, so
# config files created under a restrictive umask stay 0640 until chmod'd here.
nexus_hilbert_normalize_shared_asset_modes "$INSTALL_DIR"

# The pre-rebrand install used database/user `ongrid`; the new Compose file
# hardcodes `nexus_hilbert`. Create the role and copy the old schema before the
# manager starts, otherwise MySQL rejects the new DSN on an existing volume.
if ! nexus_hilbert_migrate_mysql; then
    log_error "database rename migration failed; the stack remains stopped"
    exit 1
fi

# Bring stack back up; gorm AutoMigrate handles schema diff.
log_info "starting stack with new version"
(
    cd "$INSTALL_DIR"
    docker compose --env-file .env up -d
)

# v0.7.20+: existing Grafana volumes from older installs predate
# GF_SECURITY_ADMIN_PASSWORD being set in compose. Grafana only honors
# that env on the very first start; on subsequent boots the password is
# whatever's in its sqlite. Force-reset it so manager's bootstrap
# goroutine can basic-auth using the .env value. Idempotent: resetting
# to the same value Grafana already holds is a no-op for behavior.
GRAFANA_PWD=$(grep -E '^GRAFANA_ADMIN_PASSWORD=' "$ENV_FILE" | cut -d= -f2- || true)
if [[ -n "$GRAFANA_PWD" ]]; then
    log_info "syncing Grafana admin password from .env"
    # Wait for Grafana sqlite to be ready (cli refuses while migrations run).
    for i in $(seq 1 20); do
        if docker exec nexus-hilbert-grafana grafana cli admin reset-admin-password "$GRAFANA_PWD" >/dev/null 2>&1; then
            log_info "Grafana admin password synced (took ~$((i*2))s)"
            break
        fi
        sleep 2
        if [[ $i -eq 20 ]]; then
            log_warn "could not sync Grafana admin password after 40s — bootstrap may fail; reset manually with:"
            log_warn "  docker exec nexus-hilbert-grafana grafana cli admin reset-admin-password \"\$(grep ^GRAFANA_ADMIN_PASSWORD= $ENV_FILE | cut -d= -f2-)\""
        fi
    done
    # Manager's bootstrap goroutine runs ~10s after its own startup. Restart
    # ongrid so it re-fires the bootstrap with the now-aligned admin pwd.
    docker restart nexus-hilbert-manager >/dev/null 2>&1 || true
fi

NEXUS_HILBERT_HTTP_PORT=$(grep -E '^NEXUS_HILBERT_HTTP_PORT=' "$ENV_FILE" | cut -d= -f2- || echo 443)
: "${NEXUS_HILBERT_HTTP_PORT:=443}"

# nginx terminates TLS on host port ${NEXUS_HILBERT_HTTP_PORT}; -k tolerates
# self-signed cert so existing installs keep working post-upgrade.
log_info "waiting for /healthz and /cmdb-readyz on https://localhost:${NEXUS_HILBERT_HTTP_PORT} (up to 90s)"
HEALTH_OK=0
for i in $(seq 1 45); do
    if curl -fsSk "https://localhost:${NEXUS_HILBERT_HTTP_PORT}/healthz" >/dev/null 2>&1 \
        && curl -fsSk "https://localhost:${NEXUS_HILBERT_HTTP_PORT}/cmdb-readyz" >/dev/null 2>&1; then
        HEALTH_OK=1
        EDGE_SWAP_COMPLETE=0
        log_info "Nexus Hilbert manager and CMDB healthy (took ~$((i*2))s)"
        break
    fi
    printf '.'
    sleep 2
done
printf '\n'
if [[ $HEALTH_OK -eq 0 ]]; then
    log_error "upgrade health check failed: Nexus Hilbert manager or CMDB did not become healthy within 90s"
    log_error "check: docker compose -f $INSTALL_DIR/docker-compose.yml logs nexus-hilbert-manager"
    log_error "       docker compose -f $INSTALL_DIR/docker-compose.yml logs nexus-hilbert-cmdb"
    if [[ -n "$EDGE_BACKUP_DIR" && -d "$EDGE_BACKUP_DIR/edge" ]]; then
        printf -v rollback_current '%q' "$INSTALL_DIR/edge"
        printf -v rollback_source '%q' "$EDGE_BACKUP_DIR/edge"
        printf -v rollback_install_dir '%q' "$INSTALL_DIR"
        log_warn "previous Edge assets retained at $EDGE_BACKUP_DIR"
        log_warn "manual Edge rollback: rm -rf -- $rollback_current && mv -- $rollback_source $rollback_current && cd $rollback_install_dir && docker compose --env-file .env up -d --force-recreate nexus-hilbert-manager nginx"
    fi
    # A health timeout needs operator diagnosis, so keep the previous Edge tree
    # available instead of letting the ERR trap perform a partial automatic
    # rollback while Compose and .env remain on the new version.
    EDGE_SWAP_COMPLETE=0
    trap - ERR
    exit 1
fi

# ---------- post-success cleanup (only when healthy) ----------
# Each upgrade leaves three things on disk that build up over many
# version bumps and have bitten today (2 disk-full incidents):
#   1. /tmp/ongrid-vN-linux{,-<arch>}/ — the extracted release tree
#      (1+ GB per version, never reused after install)
#   2. Pulled Harbor images from old versions (manager + Web)
#      — Docker keeps them forever; one set is ~500 MB
#   3. The release tarball itself in $INSTALL_DIR (430 MB per version)
#
# Skip cleanup on failed upgrades — operator may want the artefacts
# to debug.
if [[ $HEALTH_OK -eq 1 ]]; then
    log_info "post-upgrade cleanup (older artefacts)"

    # (1) Drop extracted /tmp/nexus-hilbert-v*/ and /tmp/ongrid-v*/ dirs except
    # the current upgrade. SCRIPT_DIR for this upgrade is one of those dirs, so
    # the basename = the dir we keep.
    CURRENT_TMP=$(basename "$SCRIPT_DIR")
    for d in /tmp/nexus-hilbert-v*-linux /tmp/nexus-hilbert-v*-linux-* /tmp/ongrid-v*-linux /tmp/ongrid-v*-linux-*; do
        [[ -d "$d" ]] || continue
        [[ "$(basename "$d")" == "$CURRENT_TMP" ]] && continue
        rm -rf "$d"
        log_info "  pruned /tmp/$(basename "$d")"
    done

    # (2) Old project images: keep only the version compose just brought
    # up. `docker image prune -af` would also remove cached build layers
    # for unrelated workloads; filter to this project's repositories.
    for repo in \
        harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert \
        harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-cmdb \
        harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web \
        harbor.aiops.cgzair.com/nexus-hilbert \
        harbor.aiops.cgzair.com/nexus-hilbert/nexus-hilbert-cmdb \
        harbor.aiops.cgzair.com/nexus-hilbert/nexus-hilbert-web \
        docker.cnb.cool/ongridio/ongrid \
        docker.cnb.cool/ongridio/ongrid/ongrid-cmdb \
        docker.cnb.cool/ongridio/ongrid/ongrid-web; do
        # List image refs matching <repo>:* and drop those that don't
        # match $NEW_VERSION. compose holds the running tag, so docker
        # won't actually delete an in-use image (it'll print "image is
        # being used by stopped container" warn and skip — harmless).
        docker images --format '{{.Repository}}:{{.Tag}}' \
            | awk -v prefix="$repo:" -v keep="$repo:${NEW_VERSION}" \
                'index($0, prefix) == 1 && $0 != keep' \
            | xargs -r docker rmi 2>&1 | grep -v "image is being used" || true
    done

    # The replacement was fully prepared before downtime. Once the new stack
    # is healthy the old served Edge tree is no longer needed; verified direct
    # downloads remain in /var/cache/nexus-hilbert for later installs/upgrades.
    if [[ -n "$EDGE_BACKUP_DIR" && -d "$EDGE_BACKUP_DIR" ]]; then
        if rm -rf "$EDGE_BACKUP_DIR"; then
            EDGE_BACKUP_DIR=""
        else
            log_warn "could not remove successful-upgrade Edge backup: $EDGE_BACKUP_DIR"
        fi
    fi

    # (3) Cap release tarballs in $INSTALL_DIR — keep the two newest
    # (so operators can roll back one version) and drop the rest.
    # Match the rebranded and legacy package names, both universal and
    # architecture-specific, with both .tar.gz and .tar.xz. The eight explicit
    # globs avoid .tar.* also matching .sha256.
    # `|| true` inside the group: when only one extension is present the other
    # glob stays literal and `ls` exits non-zero — harmless here, but under
    # `set -o pipefail` it would abort this best-effort cleanup step.
    { ls -1t "$INSTALL_DIR"/nexus-hilbert-v*-linux.tar.gz \
             "$INSTALL_DIR"/nexus-hilbert-v*-linux.tar.xz \
             "$INSTALL_DIR"/nexus-hilbert-v*-linux-*.tar.gz \
             "$INSTALL_DIR"/nexus-hilbert-v*-linux-*.tar.xz \
             "$INSTALL_DIR"/ongrid-v*-linux.tar.gz \
             "$INSTALL_DIR"/ongrid-v*-linux.tar.xz \
             "$INSTALL_DIR"/ongrid-v*-linux-*.tar.gz \
             "$INSTALL_DIR"/ongrid-v*-linux-*.tar.xz 2>/dev/null || true; } \
        | tail -n +3 \
        | while read -r f; do
            rm -f "$f" "${f}.sha256"
            log_info "  pruned $(basename "$f")"
        done

    log_info "disk now: $(df -h "$INSTALL_DIR" | awk 'NR==2 {print $4 " free of " $2}')"
fi

echo ""
echo "${C_BOLD}${C_CYAN}===============================================================${C_RESET}"
echo "${C_BOLD}${C_GREEN}  upgrade complete${C_RESET}"
echo "${C_BOLD}${C_CYAN}===============================================================${C_RESET}"
echo "${C_BOLD}From:${C_RESET}  ${OLD_VERSION:-unknown}"
echo "${C_BOLD}To:${C_RESET}    ${NEW_VERSION}"
echo ""
echo "Changelog: see CHANGELOG.md in the release tarball (or GitHub releases)."
echo ""
