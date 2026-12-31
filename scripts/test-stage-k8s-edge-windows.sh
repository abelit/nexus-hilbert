#!/usr/bin/env bash
# Hermetic test for scripts/stage-k8s-edge-windows.sh.
#
# Stubs kubectl to verify that the script detects the PVC's PV node and host
# path, creates a temporary hostPath Pod with the deployed web image, streams a
# windows/ tree containing every manifest artifact, swaps it into place, and
# always removes the helper Pod. It also checks that missing payloads fail
# before any kubectl call is made.
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
stage_script="$repo_root/scripts/stage-k8s-edge-windows.sh"
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

fail() {
    printf 'stage-k8s-edge-windows test failed: %s\n' "$*" >&2
    exit 1
}

[[ -x "$stage_script" ]] || fail "missing executable $stage_script"

bin_dir="$tmp_dir/bin"
mkdir -p "$bin_dir/windows-amd64" "$bin_dir/legacy-windows-amd64" "$tmp_dir/fakebin"
printf 'supervisor\n' > "$bin_dir/windows-amd64/nexus-hilbert-edge-supervisor.exe"
printf 'worker\n' > "$bin_dir/windows-amd64/nexus-hilbert-edge-worker.exe"
printf 'installer\n' > "$bin_dir/windows-amd64/nexus-hilbert-edge-installer.exe"
printf 'legacy supervisor\n' > "$bin_dir/legacy-windows-amd64/nexus-hilbert-edge-supervisor.exe"
printf 'legacy worker\n' > "$bin_dir/legacy-windows-amd64/nexus-hilbert-edge-worker.exe"
for plugin in windows_exporter otelcol-contrib mysqld_exporter postgres_exporter redis_exporter; do
    printf '%s\n' "$plugin" > "$bin_dir/windows-amd64/$plugin.exe"
    printf '%s legacy\n' "$plugin" > "$bin_dir/legacy-windows-amd64/$plugin.exe"
done

export KUBECTL_LOG="$tmp_dir/kubectl.log"
export KUBECTL_POD_YAML="$tmp_dir/pod.yaml"
export KUBECTL_TAR_STREAM="$tmp_dir/windows.tar"
export KUBECTL_POD_STATE="$tmp_dir/pod-exists"
: > "$KUBECTL_LOG"

cat > "$tmp_dir/fakebin/kubectl" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$KUBECTL_LOG"

args=("$@")
has_i=0
for arg in "${args[@]}"; do
    if [[ "$arg" == "-i" ]]; then has_i=1; fi
done

# Drop leading -n <ns> for command dispatch.
if [[ "${1:-}" == "-n" ]]; then
    shift 2
fi

case "${1:-}" in
    get)
        case "${2:-}" in
            pvc)
                printf 'nexus-hilbert-edge-artifacts-pv'
                ;;
            pv)
                case "$*" in
                    *local.path*) printf '/data/k8s/nexus-hilbert/edge-artifacts' ;;
                    *nodeAffinity*) printf 'aiops-node-172030006099\n' ;;
                    *) exit 1 ;;
                esac
                ;;
            deploy)
                printf 'harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:89e31167'
                ;;
            pod)
                [[ -f "$KUBECTL_POD_STATE" ]] || exit 1
                ;;
            *) exit 1 ;;
        esac
        ;;
    apply)
        yaml_file=
        while (( $# > 0 )); do
            if [[ "$1" == "-f" ]]; then yaml_file=$2; shift 2; continue; fi
            shift
        done
        [[ -n "$yaml_file" ]] || exit 2
        cp "$yaml_file" "$KUBECTL_POD_YAML"
        : > "$KUBECTL_POD_STATE"
        ;;
    wait)
        ;;
    exec)
        if (( has_i )); then
            cat > "$KUBECTL_TAR_STREAM"
        fi
        ;;
    delete)
        rm -f "$KUBECTL_POD_STATE"
        ;;
    *)
        echo "unexpected fake kubectl invocation: $*" >&2
        exit 2
        ;;
esac
EOF
chmod +x "$tmp_dir/fakebin/kubectl"

PATH="$tmp_dir/fakebin:$PATH" bash "$stage_script" --skip-build --bin-dir "$bin_dir" \
    >/dev/null 2>"$tmp_dir/stderr" || {
        cat "$tmp_dir/stderr" >&2
        fail "stage script exited non-zero"
    }

grep -Fq 'nodeName: aiops-node-172030006099' "$KUBECTL_POD_YAML" \
    || fail "helper Pod was not pinned to the PV node"
grep -Fq 'path: /data/k8s/nexus-hilbert/edge-artifacts' "$KUBECTL_POD_YAML" \
    || fail "helper Pod did not mount the PV host path"
grep -Fq 'image: harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:89e31167' "$KUBECTL_POD_YAML" \
    || fail "helper Pod did not use the deployed web image"

tar -tf "$KUBECTL_TAR_STREAM" > "$tmp_dir/tar.list"
for expected in \
    windows/manifest.json \
    windows/nexus-hilbert-edge-installer.exe \
    windows/nexus-hilbert-edge-supervisor-windows-amd64.exe \
    windows/nexus-hilbert-edge-worker-windows-amd64.exe \
    windows/nexus-hilbert-edge-supervisor-legacy-windows-amd64.exe \
    windows/nexus-hilbert-edge-worker-legacy-windows-amd64.exe \
    windows/windows_exporter-windows-amd64.exe \
    windows/otelcol-contrib-windows-amd64.exe \
    windows/mysqld_exporter-windows-amd64.exe \
    windows/postgres_exporter-windows-amd64.exe \
    windows/redis_exporter-windows-amd64.exe \
    windows/windows_exporter-legacy-windows-amd64.exe \
    windows/otelcol-contrib-legacy-windows-amd64.exe \
    windows/mysqld_exporter-legacy-windows-amd64.exe \
    windows/postgres_exporter-legacy-windows-amd64.exe \
    windows/redis_exporter-legacy-windows-amd64.exe; do
    grep -Fxq "$expected" "$tmp_dir/tar.list" || fail "tar stream is missing $expected"
done

grep -Fq "delete pod nexus-hilbert-edge-stager" "$KUBECTL_LOG" \
    || fail "helper Pod was not cleaned up"
[[ ! -f "$KUBECTL_POD_STATE" ]] || fail "helper Pod state survived cleanup"

# Missing plugin binaries must fail before touching the cluster.
mv "$bin_dir/windows-amd64/redis_exporter.exe" "$tmp_dir/redis_exporter.exe"
: > "$KUBECTL_LOG"
if PATH="$tmp_dir/fakebin:$PATH" bash "$stage_script" --skip-build --bin-dir "$bin_dir" \
    >/dev/null 2>"$tmp_dir/stderr"; then
    fail "stage script succeeded without a required plugin"
fi
grep -Fq 'missing artifact' "$tmp_dir/stderr" || fail "missing artifact error was not reported"
[[ ! -s "$KUBECTL_LOG" ]] || fail "kubectl ran before required artifacts were checked"

printf 'stage-k8s-edge-windows test passed\n'
