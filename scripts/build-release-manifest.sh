#!/usr/bin/env bash
# Write release-manifest.json for the payloads in a directory.
#
# Usage: build-release-manifest.sh <dir> [tag]
set -euo pipefail

dir=${1:?usage: build-release-manifest.sh <dir> [tag]}
tag=${2:-}
out="$dir/release-manifest.json"
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT

printf '{"tag":"%s","files":[' "$tag" >"$tmp"
first=1
while IFS= read -r file; do
  name="$(basename "$file")"
  case "$name" in
    *.sha256|release-manifest.json) continue ;;
  esac
  sha="$(sha256sum "$file" | awk '{print $1}')"
  size="$(wc -c <"$file" | tr -d ' ')"
  if (( first )); then
    first=0
  else
    printf ',' >>"$tmp"
  fi
  printf '{"name":"%s","sha256":"%s","size":%s}' "$name" "$sha" "$size" >>"$tmp"
done < <(find "$dir" -maxdepth 1 -type f | sort)
printf ']}\n' >>"$tmp"
mv "$tmp" "$out"
echo "wrote $out"
