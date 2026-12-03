#!/usr/bin/env bash
# Publish release assets to GitHub Releases or a customer-local RustFS bucket.
#
# Usage:
#   publish-release-assets.sh --target github|rustfs --tag <tag> <file...>
#
# GitHub env: GITHUB_REPOSITORY, GH_TOKEN/GITHUB_TOKEN.
# RustFS env: RELEASE_S3_ENDPOINT, RELEASE_ASSET_BUCKET, RELEASE_ASSET_PREFIX,
#             RELEASE_S3_ACCESS_KEY, RELEASE_S3_SECRET_KEY, RELEASE_S3_REGION.
set -euo pipefail

TARGET=""
TAG=""
FILES=()

usage() {
  echo "usage: publish-release-assets.sh --target github|rustfs --tag <tag> <file...>" >&2
  exit 2
}

die() {
  echo "publish-release-assets: $*" >&2
  exit 1
}

while (( $# > 0 )); do
  case "$1" in
    --target)
      TARGET=${2:?--target requires a value}
      shift 2
      ;;
    --tag)
      TAG=${2:?--tag requires a value}
      shift 2
      ;;
    -h|--help)
      usage
      ;;
    --*)
      usage
      ;;
    *)
      FILES+=("$1")
      shift
      ;;
  esac
done

[[ -n "$TARGET" && -n "$TAG" ]] || usage
(( ${#FILES[@]} > 0 )) || usage

uploads=()
declare -A seen=()
for file in "${FILES[@]}"; do
  [[ -s "$file" ]] || die "missing or empty file: $file"
  name="$(basename "$file")"
  if [[ "$name" != *.sha256 && "$name" != release-manifest.json ]]; then
    [[ -s "$file.sha256" ]] || die "missing sidecar: $file.sha256"
  fi
  for candidate in "$file" "$file.sha256"; do
    [[ -s "$candidate" ]] || continue
    if [[ -z "${seen[$candidate]:-}" ]]; then
      seen[$candidate]=1
      uploads+=("$candidate")
    fi
  done
done

publish_github() {
  command -v gh >/dev/null 2>&1 || die "gh is required for --target github"
  local repo=${GITHUB_REPOSITORY:-abelit/nexus-hilbert}
  if ! gh release view "$TAG" --repo "$repo" >/dev/null 2>&1; then
    gh release create "$TAG" --repo "$repo" --title "$TAG" --notes "Release $TAG"
  fi
  for file in "${uploads[@]}"; do
    gh release upload "$TAG" --repo "$repo" "$file"
  done
}

publish_rustfs() {
  command -v aws >/dev/null 2>&1 || die "aws CLI is required for --target rustfs"
  local endpoint=${RELEASE_S3_ENDPOINT:-http://rustfs:9000}
  local bucket=${RELEASE_ASSET_BUCKET:-nexus-hilbert-release}
  local prefix=${RELEASE_ASSET_PREFIX:-edge}
  local region=${RELEASE_S3_REGION:-us-east-1}
  export AWS_ACCESS_KEY_ID=${RELEASE_S3_ACCESS_KEY:?RELEASE_S3_ACCESS_KEY is required}
  export AWS_SECRET_ACCESS_KEY=${RELEASE_S3_SECRET_KEY:?RELEASE_S3_SECRET_KEY is required}
  export AWS_DEFAULT_REGION="$region"
  export AWS_EC2_METADATA_DISABLED=true

  local config
  config="$(mktemp)"
  cat >"$config" <<EOF
[default]
region = $region
s3 =
  addressing_style = path
EOF
  export AWS_CONFIG_FILE="$config"
  trap 'rm -f "$config"' RETURN

  local file name key remote remote_sha local_sha
  for file in "${uploads[@]}"; do
    name="$(basename "$file")"
    key="$prefix/$TAG/$name"
    if aws s3api head-object --bucket "$bucket" --key "$key" --endpoint-url "$endpoint" >/dev/null 2>&1; then
      remote="$(mktemp)"
      aws s3 cp "s3://$bucket/$key" "$remote" --endpoint-url "$endpoint" >/dev/null
      remote_sha="$(sha256sum "$remote" | awk '{print $1}')"
      local_sha="$(sha256sum "$file" | awk '{print $1}')"
      rm -f "$remote"
      if [[ "$remote_sha" == "$local_sha" ]]; then
        echo "skip (same sha): s3://$bucket/$key"
        continue
      fi
      die "refusing to overwrite s3://$bucket/$key with different content"
    fi
    aws s3 cp "$file" "s3://$bucket/$key" --endpoint-url "$endpoint"
    echo "uploaded: s3://$bucket/$key"
  done
}

case "$TARGET" in
  github) publish_github ;;
  rustfs) publish_rustfs ;;
  *) usage ;;
esac
