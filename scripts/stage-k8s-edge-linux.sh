#!/usr/bin/env bash
# Stage Linux Edge install artifacts and upgrade bundles into the Kubernetes
# edge-artifacts volume so nginx serves /edge/* and the Manager can resolve
# /edge/edge-bundle-linux-<arch>-<version>.tar.gz for one-click upgrades.
#
# The cloud chart mounts the edge-artifacts PVC read-only into web and manager,
# and the PVC is backed by a local PV on a specific node. This script builds
# the Linux payloads and bundles for the current VERSION, streams them into
# the PV host path through a temporary hostPath Pod scheduled on that node,
# and removes the Pod. Existing windows/ content and unrelated root files are
# left untouched.
set -euo pipefail

usage() {
    cat <<'USAGE_EOF'
usage: stage-k8s-edge-linux.sh [options]

  --namespace <ns>     Kubernetes namespace (default: cgzair-aiops)
  --claim <name>       edge artifacts PVC (default: nexus-hilbert-edge-artifacts)
  --node <name>        node hosting the local PV (default: detect from the PV)
  --host-path <path>   local PV host directory (default: detect from the PV)
  --image <ref>        helper Pod image (default: deployed nexus-hilbert-web image)
  --bin-dir <dir>      build output root (default: <repo>/bin)
  --bundle-dir <dir>   upgrade bundle directory (default: <repo>/dist/out/edge-bundles)
  --version <version>  artifact version (default: <repo>/VERSION)
  --skip-build         reuse existing binaries and bundles
  -h, --help           show this help

Stages install.sh, uninstall.sh, apply-pending-upgrade.sh, the Linux amd64 and
arm64 Edge binaries, plugin payloads, and edge-bundle-linux-<arch>-<version>.tar.gz
(+ .sha256) into <host-path>/. Run `make fetch-edge-plugins-linux
EDGE_PLUGIN_ARCHES="linux-amd64 linux-arm64"` if plugin binaries are missing.
USAGE_EOF
}

die() {
    printf '[stage-k8s-edge-linux] error: %s\n' "$*" >&2
    exit 1
}

log() {
    printf '[stage-k8s-edge-linux] %s\n' "$*" >&2
}

namespace=cgzair-aiops
claim=nexus-hilbert-edge-artifacts
node=
host_path=
image=
version=
script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd "$script_dir/.." && pwd)
bin_dir="$repo_root/bin"
bundle_dir="$repo_root/dist/out/edge-bundles"
skip_build=0

while (( $# > 0 )); do
    case "$1" in
        --namespace)
            [[ $# -ge 2 ]] || die "--namespace requires a value"
            namespace=$2
            shift 2
            ;;
        --claim)
            [[ $# -ge 2 ]] || die "--claim requires a value"
            claim=$2
            shift 2
            ;;
        --node)
            [[ $# -ge 2 ]] || die "--node requires a value"
            node=$2
            shift 2
            ;;
        --host-path)
            [[ $# -ge 2 ]] || die "--host-path requires a value"
            host_path=$2
            shift 2
            ;;
        --image)
            [[ $# -ge 2 ]] || die "--image requires a value"
            image=$2
            shift 2
            ;;
        --bin-dir)
            [[ $# -ge 2 ]] || die "--bin-dir requires a value"
            bin_dir=$2
            shift 2
            ;;
        --bundle-dir)
            [[ $# -ge 2 ]] || die "--bundle-dir requires a value"
            bundle_dir=$2
            shift 2
            ;;
        --version)
            [[ $# -ge 2 ]] || die "--version requires a value"
            version=$2
            shift 2
            ;;
        --skip-build)
            skip_build=1
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            die "unknown argument: $1 (try --help)"
            ;;
    esac
done

if [[ -z "$version" ]]; then
    [[ -f "$repo_root/VERSION" ]] || die "missing $repo_root/VERSION"
    version=$(tr -d '[:space:]' < "$repo_root/VERSION")
fi
[[ -n "$version" ]] || die "version is empty"
[[ "$version" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]] || die "invalid version: $version"

command -v kubectl >/dev/null 2>&1 || die "kubectl is required"
command -v tar >/dev/null 2>&1 || die "tar is required"
command -v sha256sum >/dev/null 2>&1 || die "sha256sum is required"

linux_arches=(linux-amd64 linux-arm64)
plugin_names=(
    node_exporter process_exporter mysqld_exporter postgres_exporter
    redis_exporter mongodb_exporter otelcol-contrib obi obi.NOTICES
)

if (( ! skip_build )); then
    log "building Linux Edge artifacts and upgrade bundles for $version"
    bundle_root=$(dirname "$bundle_dir")
    [[ "$(basename "$bundle_dir")" == "edge-bundles" ]] \
        || die "--bundle-dir must end in /edge-bundles"
    EDGE_BIN_ROOT="$bin_dir" make -C "$repo_root" --no-print-directory \
        BIN_DIR="$bin_dir" OUT="$bundle_root" \
        EDGE_PLUGIN_ARCHES="${linux_arches[*]}" \
        build-edge-linux-amd64 build-edge-linux-arm64 build-edge-bundle
fi

required=(
    "$repo_root/deploy/install/edge/install.sh"
    "$repo_root/deploy/install/edge/uninstall.sh"
    "$repo_root/deploy/install/apply-pending-upgrade.sh"
)
for arch in "${linux_arches[@]}"; do
    required+=("$bin_dir/$arch/nexus-hilbert-edge")
    for plugin in "${plugin_names[@]}"; do
        required+=("$bin_dir/$arch/$plugin")
    done
    required+=(
        "$bundle_dir/edge-bundle-$arch-$version.tar.gz"
        "$bundle_dir/edge-bundle-$arch-$version.tar.gz.sha256"
    )
done
for file in "${required[@]}"; do
    [[ -f "$file" && -s "$file" ]] \
        || die "missing artifact $file; run make fetch-edge-plugins-linux EDGE_PLUGIN_ARCHES=\"${linux_arches[*]}\" and retry"
done

for arch in "${linux_arches[@]}"; do
    bundle="$bundle_dir/edge-bundle-$arch-$version.tar.gz"
    actual=$(sha256sum "$bundle" | awk '{print $1}')
    expected=$(tr -d '[:space:]' < "$bundle.sha256")
    [[ "$actual" == "$expected" ]] \
        || die "sha256 mismatch for $(basename "$bundle")"
    internal=$(tar -xOzf "$bundle" ./VERSION 2>/dev/null | tr -d '[:space:]' || true)
    [[ "$internal" == "$version" ]] \
        || die "bundle $(basename "$bundle") VERSION is '$internal', expected '$version'"
done

stage=$(mktemp -d "${TMPDIR:-/tmp}/nexus-hilbert-k8s-linux.XXXXXX")
pod_name=nexus-hilbert-edge-linux-stager
pod_created=0
incoming=
cleanup() {
    if (( pod_created )); then
        if [[ -n "$incoming" ]]; then
            kubectl -n "$namespace" exec "$pod_name" -- rm -rf "$incoming" >/dev/null 2>&1 || true
        fi
        kubectl -n "$namespace" delete pod "$pod_name" --ignore-not-found >/dev/null 2>&1 || true
    fi
    rm -rf "$stage"
}
trap cleanup EXIT

payload="$stage/payload"
mkdir -p "$payload"
files=()
exec_files=()
data_files=()

add_payload() {
    local src=$1 name=$2 kind=$3
    install -m 0755 "$src" "$payload/$name"
    files+=("$name")
    if [[ "$kind" == "exec" ]]; then
        exec_files+=("$name")
    else
        data_files+=("$name")
    fi
}

add_payload "$repo_root/deploy/install/edge/install.sh" "install.sh" exec
add_payload "$repo_root/deploy/install/edge/uninstall.sh" "uninstall.sh" exec
add_payload "$repo_root/deploy/install/apply-pending-upgrade.sh" "apply-pending-upgrade.sh" exec
for arch in "${linux_arches[@]}"; do
    add_payload "$bin_dir/$arch/nexus-hilbert-edge" "nexus-hilbert-edge-$arch" exec
    for plugin in "${plugin_names[@]}"; do
        if [[ "$plugin" == "obi.NOTICES" ]]; then
            add_payload "$bin_dir/$arch/$plugin" "$plugin-$arch" data
        else
            add_payload "$bin_dir/$arch/$plugin" "$plugin-$arch" exec
        fi
    done
    for suffix in "" ".sha256"; do
        name="edge-bundle-$arch-$version.tar.gz$suffix"
        add_payload "$bundle_dir/$name" "$name" data
    done
done

pv=$(kubectl -n "$namespace" get pvc "$claim" -o jsonpath='{.spec.volumeName}')
[[ -n "$pv" ]] || die "PVC $namespace/$claim is not bound to a PV"
if [[ -z "$host_path" ]]; then
    host_path=$(kubectl get pv "$pv" -o jsonpath='{.spec.local.path}{.spec.hostPath.path}')
fi
if [[ -z "$node" ]]; then
    node=$(kubectl get pv "$pv" -o jsonpath='{range .spec.nodeAffinity.required.nodeSelectorTerms[0].matchExpressions[0].values[*]}{@}{"\n"}{end}' | head -n 1)
fi
if [[ -z "$image" ]]; then
    image=$(kubectl -n "$namespace" get deploy nexus-hilbert-web \
        -o jsonpath='{.spec.template.spec.containers[0].image}' 2>/dev/null || true)
fi
[[ -n "$host_path" ]] || die "cannot detect the PV host path; pass --host-path"
[[ -n "$node" ]] || die "cannot detect the PV node; pass --node"
[[ -n "$image" ]] || die "cannot detect the nexus-hilbert-web image; pass --image"

if kubectl -n "$namespace" get pod "$pod_name" >/dev/null 2>&1; then
    die "pod $namespace/$pod_name already exists; remove it and retry"
fi

pod_manifest="$stage/stager-pod.yaml"
cat > "$pod_manifest" <<POD_EOF
apiVersion: v1
kind: Pod
metadata:
  name: $pod_name
  namespace: $namespace
spec:
  restartPolicy: Never
  nodeName: $node
  containers:
    - name: stager
      image: $image
      imagePullPolicy: IfNotPresent
      command: ["sleep", "1800"]
      volumeMounts:
        - name: edge-artifacts
          mountPath: /host-edge
  volumes:
    - name: edge-artifacts
      hostPath:
        path: $host_path
        type: Directory
POD_EOF

log "scheduling helper pod on $node for $host_path"
kubectl -n "$namespace" apply -f "$pod_manifest" >/dev/null
pod_created=1
kubectl -n "$namespace" wait --for=condition=Ready "pod/$pod_name" --timeout=120s >/dev/null

incoming="/host-edge/.linux.incoming.${stage##*.}"
kubectl -n "$namespace" exec "$pod_name" -- sh -c \
    "set -eu; rm -rf '$incoming'; mkdir -p '$incoming'"
tar -C "$payload" -cf - "${files[@]}" | kubectl -n "$namespace" exec -i "$pod_name" -- \
    tar -C "$incoming" -xf -

exec_list="${exec_files[*]}"
data_list="${data_files[*]}"
kubectl -n "$namespace" exec "$pod_name" -- sh -c "
set -eu
owner=\$(stat -c '%u:%g' /host-edge)
for f in $exec_list; do
    chown \"\$owner\" \"$incoming/\$f\"
    chmod 0755 \"$incoming/\$f\"
    mv -f \"$incoming/\$f\" \"/host-edge/\$f\"
done
for f in $data_list; do
    chown \"\$owner\" \"$incoming/\$f\"
    chmod 0644 \"$incoming/\$f\"
    mv -f \"$incoming/\$f\" \"/host-edge/\$f\"
done
rm -rf '$incoming'
chmod 0755 /host-edge
"
incoming=

log "staged $version Linux artifacts and upgrade bundles into $host_path"
log "verify with: curl -kI https://<web-host>/edge/nexus-hilbert-edge-linux-amd64"
log "              curl -k  https://<web-host>/edge/edge-bundle-linux-amd64-$version.tar.gz.sha256"
