#!/usr/bin/env bash

set -euo pipefail

if [[ "$#" -ne 3 ]]; then
    echo "usage: $0 <chart-dir> <output.tgz> <app-version>" >&2
    exit 2
fi

CHART_DIR="$1"
OUTPUT="$2"
APP_VERSION="$3"
CHART_VERSION="${APP_VERSION#v}"

if [[ ! "$CHART_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
    echo "invalid chart version: $CHART_VERSION" >&2
    exit 2
fi
if [[ ! -f "$CHART_DIR/Chart.yaml" ]]; then
    echo "chart metadata missing: $CHART_DIR/Chart.yaml" >&2
    exit 2
fi

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT

mkdir -p "$(dirname "$OUTPUT")" "$tmp_dir/nexus-hilbert"
cp -R "$CHART_DIR/." "$tmp_dir/nexus-hilbert/"
awk -v chart_version="$CHART_VERSION" -v app_version="$APP_VERSION" '
    /^version:/ { print "version: " chart_version; next }
    /^appVersion:/ { print "appVersion: \"" app_version "\""; next }
    { print }
' "$tmp_dir/nexus-hilbert/Chart.yaml" > "$tmp_dir/nexus-hilbert/Chart.yaml.tmp"
mv "$tmp_dir/nexus-hilbert/Chart.yaml.tmp" "$tmp_dir/nexus-hilbert/Chart.yaml"

COPYFILE_DISABLE=1 tar -C "$tmp_dir" -czf "$OUTPUT" nexus-hilbert
