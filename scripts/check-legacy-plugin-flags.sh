#!/usr/bin/env bash
#
# Build the pinned legacy exporter host binaries with Go 1.20.14, extract the
# flags they actually accept, and cross-check them against the legacy allowlists
# in internal/edgeagent/plugins/databasemetrics.
#
# Usage: scripts/check-legacy-plugin-flags.sh <out-dir>
set -euo pipefail

usage() {
	echo "usage: $(basename "$0") <out-dir>" >&2
	exit 2
}
if [[ $# -ne 1 || -z "${1:-}" ]]; then
	usage
fi
out_dir=$1
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd -- "$script_dir/.." && pwd)
legacy_go=go1.20.14

MYSQLD_EXPORTER_VERSION=v0.15.1
POSTGRES_EXPORTER_VERSION=v0.15.0
REDIS_EXPORTER_VERSION=v1.66.0

if ! GOTOOLCHAIN=$legacy_go go version >/dev/null 2>&1; then
	echo "error: $legacy_go toolchain is unavailable" >&2
	exit 1
fi

mkdir -p -- "$out_dir"
out_dir=$(cd -- "$out_dir" && pwd)
work=$(mktemp -d)
cleanup() {
	rm -rf -- "$work"
}
trap cleanup EXIT

build_linux() {
	local name=$1 module_spec=$2 package=$3
	local dir="$work/$name"
	mkdir -p -- "$dir"
	(
		cd "$dir"
		GOTOOLCHAIN=$legacy_go go mod init probe >/dev/null 2>&1
		GOTOOLCHAIN=$legacy_go go get "$module_spec" >/dev/null
		GOTOOLCHAIN=$legacy_go CGO_ENABLED=0 go build -o "$work/$name.bin" "$package"
	)
}

build_linux mysqld_exporter "github.com/prometheus/mysqld_exporter@$MYSQLD_EXPORTER_VERSION" "github.com/prometheus/mysqld_exporter"
build_linux postgres_exporter "github.com/prometheus-community/postgres_exporter/cmd/postgres_exporter@$POSTGRES_EXPORTER_VERSION" "github.com/prometheus-community/postgres_exporter/cmd/postgres_exporter"
build_linux redis_exporter "github.com/oliver006/redis_exporter@$REDIS_EXPORTER_VERSION" "github.com/oliver006/redis_exporter"

{ "$work/mysqld_exporter.bin" --help 2>&1 || true; } \
	| grep -oE -- '--(\[no-\])?[a-zA-Z0-9_.-]+' \
	| sed -E 's/^--\[no-\]//; s/^--//' | sort -u > "$out_dir/mysql.txt"
{ "$work/postgres_exporter.bin" --help 2>&1 || true; } \
	| grep -oE -- '--(\[no-\])?[a-zA-Z0-9_.-]+' \
	| sed -E 's/^--\[no-\]//; s/^--//' | sort -u > "$out_dir/postgres.txt"
{ "$work/redis_exporter.bin" -h 2>&1 || true; } \
	| sed -nE 's/^[[:space:]]+-+([a-zA-Z0-9_.-]+).*/\1/p' | sort -u > "$out_dir/redis.txt"

for f in mysql.txt postgres.txt redis.txt; do
	[[ -s "$out_dir/$f" ]] || { echo "error: failed to extract flags into $out_dir/$f" >&2; exit 1; }
done

cd "$repo_root"
NEXUS_HILBERT_TEST_LEGACY_EXPORTER_FLAGS_DIR="$out_dir" \
	go test ./internal/edgeagent/plugins/databasemetrics -run TestLegacyAllowlistsMatchPinnedExporters -v
