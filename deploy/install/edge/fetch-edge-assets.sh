#!/usr/bin/env bash
# Download checksum-verified Edge binaries directly from CNB Release assets.

set -euo pipefail

DEST_DIR=${1:?usage: fetch-edge-assets.sh <destination> <version> [linux-amd64|linux-arm64|windows-amd64 ...]}
VERSION=${2:?version}
shift 2

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
CONFIG_FILE=${NEXUS_HILBERT_EDGE_ARTIFACT_CONFIG:-$SCRIPT_DIR/edge-artifacts.env}
CONFIG_DEPS_TAG=""
CONFIG_TARGETS=""
if [[ -f "$CONFIG_FILE" ]]; then
    CONFIG_DEPS_TAG=$(sed -n 's/^NEXUS_HILBERT_EDGE_DEPS_TAG=//p' "$CONFIG_FILE" | tail -n 1)
    CONFIG_TARGETS=$(sed -n 's/^NEXUS_HILBERT_EDGE_TARGETS=//p' "$CONFIG_FILE" | tail -n 1)
fi
VERIFY_DEPS_SCRIPT="$SCRIPT_DIR/verify-edge-deps-archive.sh"
EDGE_ASSETS_LIB="$SCRIPT_DIR/edge-assets-lib.sh"

BASE_URL=${NEXUS_HILBERT_EDGE_ARTIFACT_BASE_URL:-https://github.com/abelit/nexus-hilbert/releases/download}
DEPS_TAG=${NEXUS_HILBERT_EDGE_DEPS_TAG:-$CONFIG_DEPS_TAG}
CACHE_DIR=${NEXUS_HILBERT_EDGE_ARTIFACT_CACHE_DIR:-/var/cache/nexus-hilbert/edge-artifacts}
CURL_FLAGS=(
    --fail --location --show-error
    --retry 3 --retry-delay 3
    --connect-timeout 15 --speed-time 60 --speed-limit 1024
)
# --retry-all-errors widens `--retry` to cover non-transient HTTP errors, but it
# only exists in curl 7.71+. AliOS / CentOS 8 ship 7.61, where an unknown option
# makes curl exit 2 and every download fail. Ask curl whether it accepts the flag
# rather than parsing versions: on 7.71+ the flag set is unchanged, and on older
# curl we keep plain `--retry 3` instead of failing outright. The checksum gate in
# download_verified is unaffected either way, so a bad download still fails hard.
if curl --retry-all-errors --version >/dev/null 2>&1; then
    CURL_FLAGS+=(--retry-all-errors)
fi

if (( $# > 0 )); then
    TARGETS=("$@")
else
    raw_targets=${NEXUS_HILBERT_EDGE_TARGETS:-$CONFIG_TARGETS}
    if [[ -z "$raw_targets" ]]; then
        [[ -r "$EDGE_ASSETS_LIB" ]] || {
            echo "missing Edge target selector: $EDGE_ASSETS_LIB" >&2
            exit 1
        }
        # shellcheck source=deploy/install/edge/edge-assets-lib.sh
        source "$EDGE_ASSETS_LIB"
        raw_targets=$(nexus_hilbert_detect_host_edge_target)
    fi
    read -r -a TARGETS <<<"$raw_targets"
fi

log() { printf '[edge-assets] %s\n' "$*" >&2; }
die() { printf '[edge-assets] error: %s\n' "$*" >&2; exit 1; }

[[ "$VERSION" =~ ^v?[0-9A-Za-z][0-9A-Za-z._-]*$ ]] || die "invalid Edge version: $VERSION"
[[ -z "$DEPS_TAG" || "$DEPS_TAG" =~ ^[0-9A-Za-z][0-9A-Za-z._-]*$ ]] \
    || die "invalid dependency release tag: $DEPS_TAG"

# Dependency archives are a Linux payload; a windows-only invocation stages the
# versioned executables and must not require a dependency release tag.
needs_deps=0
for target in "${TARGETS[@]}"; do
    case "$target" in
        linux-amd64|linux-arm64) needs_deps=1 ;;
        windows-amd64) ;;
        *) die "unsupported Edge target: $target" ;;
    esac
done
if (( needs_deps == 1 )); then
    [[ -n "$DEPS_TAG" ]] || die "NEXUS_HILBERT_EDGE_DEPS_TAG is required (normally provided by edge-artifacts.env)"
fi

command -v curl >/dev/null 2>&1 || die "curl is required"
command -v sha256sum >/dev/null 2>&1 || die "sha256sum is required"
command -v tar >/dev/null 2>&1 || die "tar is required"
[[ -x "$VERIFY_DEPS_SCRIPT" ]] || die "missing dependency verifier: $VERIFY_DEPS_SCRIPT"
mkdir -p "$DEST_DIR" "$CACHE_DIR"

work=$(mktemp -d "${TMPDIR:-/tmp}/nexus-hilbert-edge-assets.XXXXXX")
trap 'rm -rf "$work"' EXIT

verify_checksum_line() {
    local file=$1 expected_name=$2 line=$3
    local expected_sha recorded_name extra actual_sha

    IFS=' ' read -r expected_sha recorded_name extra <<<"$line"
    recorded_name=${recorded_name#\*}
    [[ "$expected_sha" =~ ^[0-9a-f]{64}$ ]] || return 1
    [[ "$recorded_name" == "$expected_name" && -z "${extra:-}" ]] || return 1
    actual_sha=$(sha256sum "$file" | awk 'NR == 1 {print $1}')
    [[ "$actual_sha" == "$expected_sha" ]]
}

verify_checksum_sidecar() {
    local file=$1 sidecar=$2 line
    [[ -s "$file" && -s "$sidecar" ]] || return 1
    if ! line=$(awk 'NF {line=$0; count++} END {if (count != 1) exit 1; print line}' "$sidecar"); then
        return 1
    fi
    verify_checksum_line "$file" "$(basename "$file")" "$line"
}

download_verified() {
    local tag=$1 filename=$2
    local cache_tag_dir="$CACHE_DIR/$tag"
    local cached="$cache_tag_dir/$filename" sidecar="$cache_tag_dir/$filename.sha256"
    if verify_checksum_sidecar "$cached" "$sidecar"; then
        log "using verified cache $tag/$filename"
        printf '%s\n' "$cached"
        return 0
    fi

    local incoming="$work/incoming/$tag/$filename"
    mkdir -p "$(dirname "$incoming")" "$cache_tag_dir"
    log "downloading $BASE_URL/$tag/$filename"
    curl "${CURL_FLAGS[@]}" -o "$incoming" "$BASE_URL/$tag/$filename"
    curl "${CURL_FLAGS[@]}" -o "$incoming.sha256" "$BASE_URL/$tag/$filename.sha256"
    verify_checksum_sidecar "$incoming" "$incoming.sha256" \
        || die "checksum verification failed for $filename"
    install -m 0644 "$incoming" "$cached"
    install -m 0644 "$incoming.sha256" "$sidecar"
    printf '%s\n' "$cached"
}

deps=(
    node_exporter process_exporter mysqld_exporter postgres_exporter
    redis_exporter mongodb_exporter otelcol-contrib obi obi.NOTICES
)

# Windows plugin binaries are versioned attachments. Both variants read the
# same payload; the legacy build only changes the supervisor/worker.
# mongodb_exporter is omitted because upstream publishes no Windows asset.
windows_plugins=(
    windows_exporter otelcol-contrib mysqld_exporter postgres_exporter
    redis_exporter
)

for target in "${TARGETS[@]}"; do
    case "$target" in
        linux-amd64|linux-arm64)
            deps_name="edge-deps-${target}.tar.xz"
            edge_name="nexus-hilbert-edge-${target}-${VERSION}"
            deps_archive=$(download_verified "$DEPS_TAG" "$deps_name")
            edge_binary=$(download_verified "$VERSION" "$edge_name")

            extract_dir="$work/extract-$target"
            "$VERIFY_DEPS_SCRIPT" "$deps_archive" "$target" "$DEPS_TAG" "$extract_dir" \
                >/dev/null || die "dependency archive validation failed for $target"

            for component in "${deps[@]}"; do
                install -m 0755 "$extract_dir/$component" "$DEST_DIR/${component}-${target}"
            done
            install -m 0755 "$edge_binary" "$DEST_DIR/nexus-hilbert-edge-${target}"

            deps_sha=$(sha256sum "$deps_archive" | awk 'NR == 1 {print $1}')
            edge_sha=$(sha256sum "$edge_binary" | awk 'NR == 1 {print $1}')
            printf 'deps=%s/%s/%s sha256:%s\nedge=%s/%s/%s sha256:%s\n' \
                "$BASE_URL" "$DEPS_TAG" "$deps_name" "$deps_sha" \
                "$BASE_URL" "$VERSION" "$edge_name" "$edge_sha" \
                > "$DEST_DIR/edge-assets-${target}.ref"
            # Redirection applies the caller's umask, unlike the `install -m 0755` above.
            # The Manager container reads this file as non-root, so pin it explicitly.
            chmod 0644 "$DEST_DIR/edge-assets-${target}.ref"
            ;;
        windows-amd64)
            # Each Windows variant ships a supervisor and worker executable.
            # Flat layout, matching the Linux `<component>-<os>-<arch>`
            # naming: every payload is served directly under /edge/windows/
            # and the manifest's install_as maps it to the canonical filename.
            windows_dir="$DEST_DIR/windows"
            mkdir -p "$windows_dir"
            for component in supervisor worker; do
                windows_name="nexus-hilbert-edge-windows-amd64-${VERSION}-${component}.exe"
                windows_binary=$(download_verified "$VERSION" "$windows_name")
                install -m 0755 "$windows_binary" \
                    "$windows_dir/nexus-hilbert-edge-${component}-windows-amd64.exe"

                # The 2008 R2 variant is built separately with Go 1.20.
                legacy_name="nexus-hilbert-edge-legacy-windows-amd64-${VERSION}-${component}.exe"
                legacy_binary=$(download_verified "$VERSION" "$legacy_name")
                install -m 0755 "$legacy_binary" \
                    "$windows_dir/nexus-hilbert-edge-${component}-legacy-windows-amd64.exe"
            done
            installer_name="nexus-hilbert-edge-windows-amd64-${VERSION}-installer.exe"
            installer_binary=$(download_verified "$VERSION" "$installer_name")
            install -m 0755 "$installer_binary" "$windows_dir/nexus-hilbert-edge-installer.exe"
            # Modern and legacy variants have separate plugin payloads; the
            # manifest lists window-amd64 and legacy-windows-amd64 files.
            for plugin in "${windows_plugins[@]}"; do
                windows_name="nexus-hilbert-edge-windows-amd64-${VERSION}-${plugin}.exe"
                windows_binary=$(download_verified "$VERSION" "$windows_name")
                install -m 0755 "$windows_binary" "$windows_dir/${plugin}-windows-amd64.exe"

                legacy_plugin_name="nexus-hilbert-edge-legacy-windows-amd64-${VERSION}-${plugin}.exe"
                legacy_plugin_binary=$(download_verified "$VERSION" "$legacy_plugin_name")
                install -m 0755 "$legacy_plugin_binary" "$windows_dir/${plugin}-legacy-windows-amd64.exe"
            done

            manifest_generator=${NEXUS_HILBERT_WINDOWS_MANIFEST_GENERATOR:-}
            if [[ -z "$manifest_generator" ]]; then
                for candidate in \
                    "$SCRIPT_DIR/build-windows-manifest.sh" \
                    "$SCRIPT_DIR/../../../dist/build-windows-manifest.sh"; do
                    if [[ -f "$candidate" ]]; then
                        manifest_generator=$candidate
                        break
                    fi
                done
            fi
            [[ -n "$manifest_generator" ]] \
                || die "missing Windows manifest generator (build-windows-manifest.sh)"
            bash "$manifest_generator" "$windows_dir" "$VERSION"
            ;;
    esac
    log "verified and staged $target"
done
