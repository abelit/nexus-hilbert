#!/usr/bin/env bash
# Hermetic test for scripts/verify-k8s-edge-artifacts.sh.
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
verify_script="$repo_root/scripts/verify-k8s-edge-artifacts.sh"
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

fail() {
    printf 'verify-k8s-edge-artifacts test failed: %s\n' "$*" >&2
    exit 1
}

[[ -x "$verify_script" ]] || fail "missing executable $verify_script"

test_version=v9.9.9
bundle_dir="$tmp_dir/bundles"
fakebin="$tmp_dir/fakebin"
mkdir -p "$bundle_dir" "$fakebin"
for arch in linux-amd64 linux-arm64; do
    printf 'bundle %s\n' "$arch" > "$bundle_dir/edge-bundle-$arch-$test_version.tar.gz"
    sha256sum "$bundle_dir/edge-bundle-$arch-$test_version.tar.gz" | awk '{print $1}' \
        > "$bundle_dir/edge-bundle-$arch-$test_version.tar.gz.sha256"
done

export HELM_LOG="$tmp_dir/helm.log"
export CURL_LOG="$tmp_dir/curl.log"
export FAKE_BUNDLE_DIR="$bundle_dir"
: > "$HELM_LOG"
: > "$CURL_LOG"

cat > "$fakebin/helm" <<'HELM_EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$HELM_LOG"
if [[ "${FAKE_HELM_MISSING:-0}" == "1" ]]; then
    echo 'Error: failed to perform "FetchReference" on source: not found' >&2
    exit 1
fi
case "$*" in
    *"show chart oci://harbor.example/aiopsnexusnova/charts/nexus-hilbert-edge"*"--version 9.9.9"*)
        printf 'apiVersion: v2\nname: nexus-hilbert-edge\nversion: 9.9.9\n'
        ;;
    *)
        echo "unexpected helm invocation: $*" >&2
        exit 2
        ;;
esac
HELM_EOF
cat > "$fakebin/uname" <<'UNAME_EOF'
#!/usr/bin/env bash
if [[ "${1:-}" == "-m" ]]; then
    printf 'x86_64\n'
    exit 0
fi
exec /usr/bin/uname "$@"
UNAME_EOF
cat > "$fakebin/curl" <<'CURL_EOF'
#!/usr/bin/env bash
set -euo pipefail
url=
out=
head=0
while (( $# > 0 )); do
    case "$1" in
        -o) out=$2; shift 2 ;;
        -I) head=1; shift ;;
        -k|-s|-f|-L) shift ;;
        --max-time) shift 2 ;;
        *) url=$1; shift ;;
    esac
done
[[ -n "$url" ]] || exit 2
printf '%s\n' "$url" >> "$CURL_LOG"

case "$url" in
    https://harbor.example/api/v2.0/projects/aiopsnexusnova/repositories/nexus-hilbert-edge/artifacts/v9.9.9)
        if [[ "${FAKE_IMAGE_MISSING:-0}" == "1" ]]; then exit 22; fi
        if [[ "${FAKE_IMAGE_ARCHES:-amd64,arm64}" == "amd64" ]]; then
            printf '{"references":[{"platform":{"os":"linux","architecture":"amd64"}}]}\n'
        else
            printf '{"references":[{"platform":{"os":"linux","architecture":"amd64"}},{"platform":{"os":"linux","architecture":"arm64"}}]}\n'
        fi
        ;;
    https://nx.example/edge/edge-bundle-*.tar.gz.sha256)
        name=${url##*/}
        name=${name%.sha256}
        sha256sum "$FAKE_BUNDLE_DIR/$name" | awk '{print $1}'
        ;;
    https://nx.example/edge/edge-bundle-*.tar.gz)
        if [[ "${FAKE_BUNDLE_MISSING:-0}" == "1" ]]; then exit 22; fi
        cat "$FAKE_BUNDLE_DIR/${url##*/}"
        ;;
    https://nx.example/edge/nexus-hilbert-edge-linux-amd64)
        if (( head )); then
            printf 'HTTP/1.1 200 OK\n'
        elif [[ -n "$out" ]]; then
            printf '#!/bin/sh\necho "nexus-hilbert-edge %s"\n' "${FAKE_EDGE_VERSION:-v9.9.9}" > "$out"
        else
            exit 2
        fi
        ;;
    https://nx.example/edge/windows/manifest.json)
        printf '{"schema":1,"version":"%s"}\n' "${FAKE_WINDOWS_VERSION:-v9.9.9}"
        ;;
    *)
        echo "unexpected curl URL: $url" >&2
        exit 22
        ;;
esac
CURL_EOF
chmod +x "$fakebin/helm" "$fakebin/uname" "$fakebin/curl"

run_verify() {
    PATH="$fakebin:$PATH" bash "$verify_script" \
        --version "$test_version" --public-url https://nx.example --registry harbor.example \
        --bundle-dir "$bundle_dir" "$@"
}

run_verify >"$tmp_dir/out" 2>"$tmp_dir/err" || {
    cat "$tmp_dir/out" "$tmp_dir/err" >&2
    fail "verify script failed on a complete artifact set"
}
grep -Fq 'all checks passed for v9.9.9' "$tmp_dir/out" || fail "success summary missing"
grep -Fq 'chart oci://harbor.example/aiopsnexusnova/charts/nexus-hilbert-edge:9.9.9' "$tmp_dir/out" \
    || fail "chart pass line missing"
grep -Fq 'image harbor.example/aiopsnexusnova/nexus-hilbert-edge:v9.9.9' "$tmp_dir/out" \
    || fail "image pass line missing"
grep -Fq 'linux/amd64,linux/arm64' "$tmp_dir/out" || fail "image platforms missing"
grep -Fq 'windows manifest' "$tmp_dir/out" || fail "windows manifest pass line missing"

# Missing chart must fail while still reporting other checks.
if FAKE_HELM_MISSING=1 run_verify >"$tmp_dir/out" 2>"$tmp_dir/err"; then
    fail "verify script passed with a missing chart"
fi
grep -Fq 'FAIL chart' "$tmp_dir/err" || fail "missing chart failure not reported"
grep -Fq 'PASS image' "$tmp_dir/out" || fail "verify script stopped after chart failure"

# Missing required platform must fail; narrowing --arches makes it pass.
if FAKE_IMAGE_ARCHES=amd64 run_verify >"$tmp_dir/out" 2>"$tmp_dir/err"; then
    fail "verify script passed with a missing arm64 platform"
fi
grep -Fq 'missing platform(s): linux/arm64' "$tmp_dir/err" || fail "missing platform failure not reported"
FAKE_IMAGE_ARCHES=amd64 run_verify --arches linux/amd64 >"$tmp_dir/out" 2>"$tmp_dir/err" \
    || fail "verify script rejected amd64 when only amd64 was required"

# Wrong served Edge binary version must fail.
if FAKE_EDGE_VERSION=v0.0.0 run_verify >"$tmp_dir/out" 2>"$tmp_dir/err"; then
    fail "verify script passed with a wrong Edge binary version"
fi
grep -Fq 'loose edge binary' "$tmp_dir/err" || fail "Edge binary version failure not reported"

# Missing upgrade bundle must fail.
if FAKE_BUNDLE_MISSING=1 run_verify >"$tmp_dir/out" 2>"$tmp_dir/err"; then
    fail "verify script passed with a missing bundle"
fi
grep -Fq 'bundle missing:' "$tmp_dir/err" || fail "missing bundle failure not reported"

# Wrong Windows manifest version must fail.
if FAKE_WINDOWS_VERSION=v0.0.0 run_verify >"$tmp_dir/out" 2>"$tmp_dir/err"; then
    fail "verify script passed with a wrong Windows manifest version"
fi
grep -Fq 'windows manifest version' "$tmp_dir/err" || fail "Windows manifest version failure not reported"

printf 'verify-k8s-edge-artifacts test passed\n'
