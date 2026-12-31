#!/usr/bin/env bash
#
# Build the Go 1.20-compatible minimal otelcol-contrib distribution used by
# the legacy Windows plugins (logs/traces). Collector v0.94.0 is the newest
# release line whose core module still declares go 1.20; the distribution only
# contains the components the edge renders, so Windows 2008 R2 / 2012 / 2012 R2
# get the same plugin capabilities without shipping unused components.
#
# Usage: tools/build-legacy-otelcol.sh <linux-amd64|windows-amd64> <out-file>
set -euo pipefail

usage() {
	echo "usage: $(basename "$0") <linux-amd64|windows-amd64> <out-file>" >&2
	exit 2
}

if [[ $# -ne 2 || -z "${1:-}" || -z "${2:-}" ]]; then
	usage
fi
target=$1
out_file=$2
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd -- "$script_dir/.." && pwd)
config_src="$repo_root/tools/legacy-otelcol/builder-config.yaml"

case "$target" in
	linux-amd64) goos=linux goarch=amd64 exe_suffix="" ;;
	windows-amd64) goos=windows goarch=amd64 exe_suffix=".exe" ;;
	*) echo "error: unsupported target $target" >&2; usage ;;
esac

legacy_go=go1.20.14
if ! GOTOOLCHAIN=$legacy_go go version >/dev/null 2>&1; then
	echo "error: $legacy_go toolchain is unavailable; cannot build legacy collector" >&2
	exit 1
fi
[[ -f "$config_src" ]] || { echo "error: missing $config_src" >&2; exit 1; }

work=$(mktemp -d)
cleanup() {
	rm -rf -- "$work"
}
trap cleanup EXIT

cp -- "$config_src" "$work/builder-config.yaml"
(
	cd "$work"
	GOTOOLCHAIN=$legacy_go GOBIN="$work/bin" go install go.opentelemetry.io/collector/cmd/builder@v0.94.0
	# OCB v0.94's default module step runs `go get cloud.google.com/go` (latest),
	# which upgrades shared dependencies (grpc/otel) to releases requiring Go
	# 1.21+. Generate sources only, then tidy with Go 1.20 so every dependency
	# stays on the v0.94.0-compatible graph.
	GOTOOLCHAIN=$legacy_go "$work/bin/builder" --config="$work/builder-config.yaml" --skip-get-modules --skip-compilation
	cd "$work/dist"
	GOTOOLCHAIN=$legacy_go go mod tidy -compat=1.20
	GOTOOLCHAIN=$legacy_go GOOS=$goos GOARCH=$goarch CGO_ENABLED=0 \
		go build -trimpath -ldflags="-s -w" -o "nexus-hilbert-otelcol-legacy$exe_suffix" .
)

binary="$work/dist/nexus-hilbert-otelcol-legacy$exe_suffix"
[[ -s "$binary" ]] || { echo "error: builder did not produce $binary" >&2; exit 1; }
mkdir -p -- "$(dirname -- "$out_file")"
install -m 0755 -- "$binary" "$out_file"
echo "built $out_file ($(wc -c <"$out_file") bytes)"
