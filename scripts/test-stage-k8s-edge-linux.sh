#!/usr/bin/env bash
# Hermetic test for scripts/stage-k8s-edge-linux.sh.
#
# Stubs kubectl to verify that the script detects the PVC's PV node and host
# path, creates a temporary hostPath Pod with the deployed web image, streams
# the Linux payloads and upgrade bundles, moves them into the PV root, and
# always removes the helper Pod. Missing artifacts and mismatched bundle
# versions must fail before any kubectl call is made.
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
stage_script="$repo_root/scripts/stage-k8s-edge-linux.sh"
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

fail() {
    printf 'stage-k8s-edge-linux test failed: %s\n' "$*" >&2
    exit 1
}

[[ -x "$stage_script" ]] || fail "missing executable $stage_script"

test_version=vtest
bin_dir="$tmp_dir/bin"
bundle_dir="$tmp_dir/bundles/edge-bundles"
mkdir -p "$bin_dir/linux-amd64" "$bin_dir/linux-arm64" "$bundle_dir" "$tmp_dir/fakebin"
plugins=(node_exporter process_exporter mysqld_exporter postgres_exporter redis_exporter mongodb_exporter otelcol-contrib obi obi.NOTICES)
for arch in linux-amd64 linux-arm64; do
    printf 'edge %s\n' "$arch" > "$bin_dir/$arch/nexus-hilbert-edge"
    for plugin in "${plugins[@]}"; do
        printf '%s %s\n' "$plugin" "$arch" > "$bin_dir/$arch/$plugin"
    done
    work="$tmp_dir/bundle-work-$arch"
    mkdir -p "$work"
    printf '%s\n' "$test_version" > "$work/VERSION"
    bundle="$bundle_dir/edge-bundle-$arch-$test_version.tar.gz"
    tar -C "$work" -czf "$bundle" .
    sha256sum "$bundle" | awk '{print $1}' > "$bundle.sha256"
done

export KUBECTL_LOG="$tmp_dir/kubectl.log"
export KUBECTL_POD_YAML="$tmp_dir/pod.yaml"
export KUBECTL_TAR_STREAM="$tmp_dir/linux.tar"
export KUBECTL_POD_STATE="$tmp_dir/pod-exists"
: > "$KUBECTL_LOG"

cat > "$tmp_dir/fakebin/kubectl" <<'KUBECTL_EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$KUBECTL_LOG"

args=("$@")
has_i=0
for arg in "${args[@]}"; do
    if [[ "$arg" == "-i" ]]; then has_i=1; fi
done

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
                printf 'harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:87ee3d51'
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
KUBECTL_EOF
chmod +x "$tmp_dir/fakebin/kubectl"

PATH="$tmp_dir/fakebin:$PATH" bash "$stage_script" \
    --skip-build --bin-dir "$bin_dir" --bundle-dir "$bundle_dir" --version "$test_version" \
    >/dev/null 2>"$tmp_dir/stderr" || {
        cat "$tmp_dir/stderr" >&2
        fail "stage script exited non-zero"
    }

grep -Fq 'nodeName: aiops-node-172030006099' "$KUBECTL_POD_YAML" \
    || fail "helper Pod was not pinned to the PV node"
grep -Fq 'path: /data/k8s/nexus-hilbert/edge-artifacts' "$KUBECTL_POD_YAML" \
    || fail "helper Pod did not mount the PV host path"
grep -Fq 'image: harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:87ee3d51' "$KUBECTL_POD_YAML" \
    || fail "helper Pod did not use the deployed web image"

tar -tf "$KUBECTL_TAR_STREAM" > "$tmp_dir/tar.list"
for expected in \
    install.sh uninstall.sh apply-pending-upgrade.sh \
    nexus-hilbert-edge-linux-amd64 nexus-hilbert-edge-linux-arm64 \
    obi.NOTICES-linux-amd64 obi.NOTICES-linux-arm64 \
    edge-bundle-linux-amd64-vtest.tar.gz edge-bundle-linux-amd64-vtest.tar.gz.sha256 \
    edge-bundle-linux-arm64-vtest.tar.gz edge-bundle-linux-arm64-vtest.tar.gz.sha256; do
    grep -Fxq "$expected" "$tmp_dir/tar.list" || fail "tar stream is missing $expected"
done
for arch in linux-amd64 linux-arm64; do
    for plugin in node_exporter process_exporter mysqld_exporter postgres_exporter redis_exporter mongodb_exporter otelcol-contrib obi; do
        grep -Fxq "$plugin-$arch" "$tmp_dir/tar.list" || fail "tar stream is missing $plugin-$arch"
    done
done
if grep -Fxq '.' "$tmp_dir/tar.list" || grep -Fxq './' "$tmp_dir/tar.list"; then
    fail "tar stream must list files explicitly, not the staging directory itself"
fi
grep -Fq 'chmod 0755 /host-edge' "$KUBECTL_LOG" \
    || fail "PV root directory permissions were not restored"
grep -Fq 'mv -f' "$KUBECTL_LOG" \
    || fail "payload files were not moved into the PV root"
grep -Fq "delete pod nexus-hilbert-edge-linux-stager" "$KUBECTL_LOG" \
    || fail "helper Pod was not cleaned up"
[[ ! -f "$KUBECTL_POD_STATE" ]] || fail "helper Pod state survived cleanup"

# Missing plugin binaries must fail before touching the cluster.
mv "$bin_dir/linux-arm64/redis_exporter" "$tmp_dir/redis_exporter"
: > "$KUBECTL_LOG"
if PATH="$tmp_dir/fakebin:$PATH" bash "$stage_script" \
        --skip-build --bin-dir "$bin_dir" --bundle-dir "$bundle_dir" --version "$test_version" \
        >/dev/null 2>"$tmp_dir/stderr"; then
    fail "stage script succeeded without a required plugin"
fi
grep -Fq 'missing artifact' "$tmp_dir/stderr" || fail "missing artifact error was not reported"
[[ ! -s "$KUBECTL_LOG" ]] || fail "kubectl ran before required artifacts were checked"
mv "$tmp_dir/redis_exporter" "$bin_dir/linux-arm64/redis_exporter"

# A bundle whose embedded VERSION differs from the requested version must fail
# before touching the cluster.
wrong_work="$tmp_dir/wrong-bundle"
mkdir -p "$wrong_work"
printf 'v0.0.0\n' > "$wrong_work/VERSION"
bundle="$bundle_dir/edge-bundle-linux-arm64-$test_version.tar.gz"
tar -C "$wrong_work" -czf "$bundle" .
sha256sum "$bundle" | awk '{print $1}' > "$bundle.sha256"
: > "$KUBECTL_LOG"
if PATH="$tmp_dir/fakebin:$PATH" bash "$stage_script" \
        --skip-build --bin-dir "$bin_dir" --bundle-dir "$bundle_dir" --version "$test_version" \
        >/dev/null 2>"$tmp_dir/stderr"; then
    fail "stage script accepted a bundle with the wrong VERSION"
fi
grep -Fq 'VERSION' "$tmp_dir/stderr" || fail "bundle VERSION mismatch was not reported"
[[ ! -s "$KUBECTL_LOG" ]] || fail "kubectl ran before bundle VERSION was checked"

printf 'stage-k8s-edge-linux test passed\n'
