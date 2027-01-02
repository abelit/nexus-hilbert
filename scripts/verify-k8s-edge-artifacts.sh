#!/usr/bin/env bash
# Read-only consistency check for the Kubernetes Edge release artifacts:
#   - Harbor Helm chart
#   - Harbor Edge image (and requested platforms)
#   - edge-artifacts HTTP payloads: Linux bundles, loose Edge binary, Windows manifest
set -euo pipefail

usage() {
    cat <<'USAGE_EOF'
usage: verify-k8s-edge-artifacts.sh [options]

  --version <version>      release version (default: <repo>/VERSION)
  --public-url <url>       console public origin, e.g. https://nxhilbert.aiops.cgzair.com
  --registry <host>        Harbor registry (default: harbor.aiops.cgzair.com)
  --project <name>         Harbor project (default: aiopsnexusnova)
  --chart-repo <path>      chart repository (default: charts/nexus-hilbert-edge)
  --image-repo <name>      Edge image repository (default: nexus-hilbert-edge)
  --arches <list>          required platforms, comma-separated
                           (default: linux/amd64,linux/arm64)
  --bundle-dir <dir>       local bundle directory
                           (default: <repo>/dist/out/edge-bundles)
  --timeout <seconds>      HTTP timeout in seconds (default: 30)
  -h, --help               show this help

Checks Helm chart availability, Harbor Edge image availability/platforms,
served Linux upgrade bundles and checksums, the served loose Linux Edge
binary version, and the served Windows manifest version. Read-only; exits
non-zero when any check fails.
USAGE_EOF
}

die() {
    printf '[verify-k8s-edge-artifacts] error: %s\n' "$*" >&2
    exit 1
}

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd "$script_dir/.." && pwd)
version=
public_url=${NEXUS_HILBERT_PUBLIC_URL:-}
registry=harbor.aiops.cgzair.com
project=aiopsnexusnova
chart_repo=charts/nexus-hilbert-edge
image_repo=nexus-hilbert-edge
arches=linux/amd64,linux/arm64
bundle_dir="$repo_root/dist/out/edge-bundles"
timeout=30

while (( $# > 0 )); do
    case "$1" in
        --version)
            [[ $# -ge 2 ]] || die "--version requires a value"
            version=$2
            shift 2
            ;;
        --public-url)
            [[ $# -ge 2 ]] || die "--public-url requires a value"
            public_url=$2
            shift 2
            ;;
        --registry)
            [[ $# -ge 2 ]] || die "--registry requires a value"
            registry=$2
            shift 2
            ;;
        --project)
            [[ $# -ge 2 ]] || die "--project requires a value"
            project=$2
            shift 2
            ;;
        --chart-repo)
            [[ $# -ge 2 ]] || die "--chart-repo requires a value"
            chart_repo=$2
            shift 2
            ;;
        --image-repo)
            [[ $# -ge 2 ]] || die "--image-repo requires a value"
            image_repo=$2
            shift 2
            ;;
        --arches)
            [[ $# -ge 2 ]] || die "--arches requires a value"
            arches=$2
            shift 2
            ;;
        --bundle-dir)
            [[ $# -ge 2 ]] || die "--bundle-dir requires a value"
            bundle_dir=$2
            shift 2
            ;;
        --timeout)
            [[ $# -ge 2 ]] || die "--timeout requires a value"
            timeout=$2
            shift 2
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
[[ -n "$public_url" ]] || die "--public-url (or NEXUS_HILBERT_PUBLIC_URL) is required"
[[ "$public_url" != */ ]] || public_url=${public_url%/}
[[ "$timeout" =~ ^[1-9][0-9]*$ ]] || die "--timeout must be a positive integer"

for tool in curl helm sha256sum jq; do
    command -v "$tool" >/dev/null 2>&1 || die "$tool is required"
done

chart_version=${version#v}
failures=0
pass() { printf 'PASS %s\n' "$*"; }
fail() { printf 'FAIL %s\n' "$*" >&2; failures=$((failures + 1)); }

tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/nexus-hilbert-verify-edge.XXXXXX")
trap 'rm -rf "$tmp_dir"' EXIT

# 1. Helm chart in Harbor OCI.
chart_ref="oci://$registry/$project/$chart_repo"
if helm_output=$(helm show chart "$chart_ref" --version "$chart_version" \
        --insecure-skip-tls-verify 2>&1); then
    if printf '%s\n' "$helm_output" | grep -Eq "^version:[[:space:]]*${chart_version}[[:space:]]*$"; then
        pass "chart $chart_ref:$chart_version"
    else
        fail "chart $chart_ref:$chart_version returned unexpected metadata"
    fi
else
    fail "chart $chart_ref:$chart_version unavailable: $(printf '%s\n' "$helm_output" | tail -n 1)"
fi

# 2. Harbor Edge image and requested platforms.
image_ref="$registry/$project/$image_repo:$version"
api_base="https://$registry/api/v2.0/projects/$project/repositories"
encoded_image_repo=$(printf '%s' "$image_repo" | jq -sRr @uri)
if image_json=$(curl -ksfL --max-time "$timeout" \
        "$api_base/$encoded_image_repo/artifacts/$version"); then
    available_arches=$(printf '%s' "$image_json" | jq -r '
        if ((.references // []) | length) > 0 then
            .references[]?
            | select(.platform.os == "linux")
            | "linux/" + .platform.architecture
        elif (.extra_attrs.os // "") != "" and (.extra_attrs.architecture // "") != "" then
            .extra_attrs.os + "/" + .extra_attrs.architecture
        else empty end
    ' 2>/dev/null | sort -u || true)
    if [[ -z "$available_arches" ]]; then
        fail "image $image_ref exists but platforms could not be determined"
    else
        missing_arches=()
        IFS=',' read -r -a wanted_arches <<< "$arches"
        for wanted in "${wanted_arches[@]}"; do
            if ! printf '%s\n' "$available_arches" | grep -Fxq "$wanted"; then
                missing_arches+=("$wanted")
            fi
        done
        if (( ${#missing_arches[@]} == 0 )); then
            pass "image $image_ref (platforms: $(printf '%s' "$available_arches" | paste -sd, -))"
        else
            fail "image $image_ref missing platform(s): ${missing_arches[*]} (available: $(printf '%s' "$available_arches" | paste -sd, -))"
        fi
    fi
else
    fail "image $image_ref unavailable in Harbor"
fi

# 3. Served Linux upgrade bundles + checksums.
for arch in linux-amd64 linux-arm64; do
    bundle_name="edge-bundle-$arch-$version.tar.gz"
    bundle_url="$public_url/edge/$bundle_name"
    sha_url="$public_url/edge/$bundle_name.sha256"
    if ! curl -ksfI --max-time "$timeout" "$bundle_url" >/dev/null; then
        fail "bundle missing: $bundle_url"
        continue
    fi
    if ! sidecar=$(curl -ksfL --max-time "$timeout" "$sha_url"); then
        fail "bundle checksum missing: $sha_url"
        continue
    fi
    sidecar=$(printf '%s' "$sidecar" | tr -d '[:space:]')
    if [[ ! "$sidecar" =~ ^[0-9a-f]{64}$ ]]; then
        fail "bundle checksum invalid: $sha_url"
        continue
    fi
    if [[ -f "$bundle_dir/$bundle_name" ]]; then
        actual_sha=$(sha256sum "$bundle_dir/$bundle_name" | awk '{print $1}')
        if [[ "$actual_sha" == "$sidecar" ]]; then
            pass "bundle $bundle_url (sha256 matches local build)"
        else
            fail "bundle $bundle_name checksum mismatch: served $sidecar, local $actual_sha"
        fi
    else
        actual_sha=$(curl -ksfL --max-time "$timeout" "$bundle_url" | sha256sum | awk '{print $1}')
        if [[ "$actual_sha" == "$sidecar" ]]; then
            pass "bundle $bundle_url (sha256 matches download)"
        else
            fail "bundle $bundle_name checksum mismatch: served $sidecar, download $actual_sha"
        fi
    fi
done

# 4. Served loose Linux Edge binary version (host architecture).
case "$(uname -m)" in
    x86_64|amd64) host_arch=linux-amd64 ;;
    aarch64|arm64) host_arch=linux-arm64 ;;
    *) host_arch=linux-amd64 ;;
esac
edge_url="$public_url/edge/nexus-hilbert-edge-$host_arch"
edge_file="$tmp_dir/nexus-hilbert-edge"
if curl -ksfL --max-time "$timeout" -o "$edge_file" "$edge_url"; then
    chmod 0755 "$edge_file"
    edge_version=$( "$edge_file" --version 2>&1 || true )
    if [[ "$edge_version" == "nexus-hilbert-edge $version" ]]; then
        pass "loose edge binary $edge_url ($edge_version)"
    else
        fail "loose edge binary $edge_url version is '$edge_version', expected 'nexus-hilbert-edge $version'"
    fi
else
    fail "loose edge binary missing: $edge_url"
fi

# 5. Windows manifest version.
windows_url="$public_url/edge/windows/manifest.json"
if manifest=$(curl -ksfL --max-time "$timeout" "$windows_url"); then
    manifest_version=$(printf '%s' "$manifest" | jq -r '.version // empty' 2>/dev/null || true)
    if [[ "$manifest_version" == "$version" ]]; then
        pass "windows manifest $windows_url ($manifest_version)"
    else
        fail "windows manifest version is '$manifest_version', expected '$version'"
    fi
else
    fail "windows manifest missing: $windows_url"
fi

if (( failures > 0 )); then
    printf '[verify-k8s-edge-artifacts] %d check(s) failed for %s\n' "$failures" "$version" >&2
    exit 1
fi
printf '[verify-k8s-edge-artifacts] all checks passed for %s\n' "$version"
