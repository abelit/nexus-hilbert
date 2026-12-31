#!/usr/bin/env bash
#
# Build the legacy Windows plugin binaries with Go 1.20.14. Go 1.21+ binaries
# require Windows 10 / Server 2016, so Windows Server 2008 R2 SP1, 2012 and
# 2012 R2 use these pinned source versions built with the legacy toolchain.
#
# Usage: tools/build-legacy-windows-plugins.sh <out-dir>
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

WINDOWS_EXPORTER_VERSION=v0.24.0
MYSQLD_EXPORTER_VERSION=v0.15.1
POSTGRES_EXPORTER_VERSION=v0.15.0
REDIS_EXPORTER_VERSION=v1.66.0

if ! GOTOOLCHAIN=$legacy_go go version >/dev/null 2>&1; then
	echo "error: $legacy_go toolchain is unavailable; cannot build legacy Windows plugins" >&2
	exit 1
fi

mkdir -p -- "$out_dir"
out_dir=$(cd -- "$out_dir" && pwd)
work=$(mktemp -d)
cleanup() {
	rm -rf -- "$work"
}
trap cleanup EXIT

build_exporter() {
	local name=$1 module_spec=$2 package=$3
	local dir="$work/$name"
	mkdir -p -- "$dir"
	(
		cd "$dir"
		GOTOOLCHAIN=$legacy_go go mod init probe >/dev/null 2>&1
		GOTOOLCHAIN=$legacy_go go get "$module_spec"
		GOTOOLCHAIN=$legacy_go GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
			go build -trimpath -ldflags "-s -w" -o "$out_dir/$name.exe" "$package"
	)
}

build_exporter windows_exporter "github.com/prometheus-community/windows_exporter@$WINDOWS_EXPORTER_VERSION" "github.com/prometheus-community/windows_exporter"
build_exporter mysqld_exporter "github.com/prometheus/mysqld_exporter@$MYSQLD_EXPORTER_VERSION" "github.com/prometheus/mysqld_exporter"
build_exporter postgres_exporter "github.com/prometheus-community/postgres_exporter/cmd/postgres_exporter@$POSTGRES_EXPORTER_VERSION" "github.com/prometheus-community/postgres_exporter/cmd/postgres_exporter"
build_exporter redis_exporter "github.com/oliver006/redis_exporter@$REDIS_EXPORTER_VERSION" "github.com/oliver006/redis_exporter"
bash "$repo_root/tools/build-legacy-otelcol.sh" windows-amd64 "$out_dir/otelcol-contrib.exe"

pe_subsystem_version() {
	python3 - "$1" <<'PY'
import struct, sys
data = open(sys.argv[1], "rb").read()
pe = struct.unpack_from("<I", data, 0x3C)[0]
if data[pe:pe+4] != b"PE\0\0":
    raise SystemExit("missing PE signature")
major, minor = struct.unpack_from("<HH", data, pe + 24 + 48)
print(f"{major}.{minor}")
PY
}

for name in windows_exporter otelcol-contrib mysqld_exporter postgres_exporter redis_exporter; do
	path="$out_dir/$name.exe"
	[[ -s "$path" ]] || { echo "error: $path is missing or empty" >&2; exit 1; }
	version_output=$(GOTOOLCHAIN=$legacy_go go version -m "$path")
	first_line=${version_output%%$'\n'*}
	[[ "$first_line" == *"$legacy_go"* ]] || { echo "error: $name.exe was not built with $legacy_go: $first_line" >&2; exit 1; }
	pe_version=$(pe_subsystem_version "$path")
	[[ "$pe_version" == "6.1" ]] || { echo "error: $name.exe PE subsystem version $pe_version, want 6.1" >&2; exit 1; }
	echo "built $path ($(wc -c <"$path") bytes, $first_line, PE $pe_version)"
done
