#!/usr/bin/env bash
# Mirror a GitHub Release into a customer-local RustFS release bucket.
#
# Usage: sync-release-assets.sh --from github --tag <tag> --to rustfs
set -euo pipefail

FROM=""
TAG=""
TO=""
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

usage() {
  echo "usage: sync-release-assets.sh --from github --tag <tag> --to rustfs" >&2
  exit 2
}

die() {
  echo "sync-release-assets: $*" >&2
  exit 1
}

while (( $# > 0 )); do
  case "$1" in
    --from) FROM=${2:?--from requires a value}; shift 2 ;;
    --tag) TAG=${2:?--tag requires a value}; shift 2 ;;
    --to) TO=${2:?--to requires a value}; shift 2 ;;
    -h|--help) usage ;;
    *) usage ;;
  esac
done

[[ "$FROM" == github && "$TO" == rustfs && -n "$TAG" ]] || usage
command -v gh >/dev/null 2>&1 || die "gh is required"
command -v jq >/dev/null 2>&1 || die "jq is required"

repo=${GITHUB_REPOSITORY:-abelit/nexus-hilbert}
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
download="$work/download"
mkdir -p "$download"

gh release download "$TAG" --repo "$repo" --pattern release-manifest.json --dir "$work"
manifest="$work/release-manifest.json"
[[ -s "$manifest" ]] || die "release manifest missing: $TAG"

mapfile -t names < <(jq -r '.files[].name' "$manifest")
(( ${#names[@]} > 0 )) || die "release manifest has no files: $TAG"

for name in "${names[@]}"; do
  gh release download "$TAG" --repo "$repo" --pattern "$name" --dir "$download"
  gh release download "$TAG" --repo "$repo" --pattern "$name.sha256" --dir "$download"
done

(
  cd "$download"
  for name in "${names[@]}"; do
    sha256sum -c "$name.sha256"
  done
)

"$SCRIPT_DIR/publish-release-assets.sh" --target rustfs --tag "$TAG" "$manifest" "$download"/*
