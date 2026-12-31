#!/usr/bin/env bash
#
# Hermetic test for the Go 1.20 legacy Windows build harness.
#
# Builds the Windows edge executables and all five legacy plugins into a
# temporary directory, verifies they are non-empty, built by Go 1.20.14, and
# carry PE subsystem 6.01, then validates the legacy collector configs with a
# Linux Go 1.20 minimal collector. Nothing is written inside the repository.
set -euo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd -- "$script_dir/.." && pwd)

legacy_go=go1.20.14

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

# Fail loudly and early if the real Go 1.20 toolchain cannot be downloaded or
# unpacked. Go 1.21+ cannot produce binaries for Windows Server 2008 R2, so a
# silent fallback to the default toolchain would be worse than failing.
if ! GOTOOLCHAIN=$legacy_go go version >/dev/null 2>&1; then
	echo "FAIL: the $legacy_go toolchain is unavailable." >&2
	echo "The legacy Windows build requires a real Go 1.20.x toolchain; Go 1.21+ binaries do not run on Windows Server 2008 R2." >&2
	echo "Ensure the Go module proxy is reachable, or install it explicitly:" >&2
	echo "  go install golang.org/dl/$legacy_go@latest && $legacy_go download" >&2
	exit 1
fi

out_dir=$(mktemp -d)
cleanup() {
	rm -rf -- "$out_dir"
}
trap cleanup EXIT

bash "$repo_root/tools/build-legacy-windows.sh" "$out_dir"
bash "$repo_root/tools/build-legacy-windows-plugins.sh" "$out_dir"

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

for artifact in nexus-hilbert-edge-supervisor.exe nexus-hilbert-edge-worker.exe \
	windows_exporter.exe otelcol-contrib.exe mysqld_exporter.exe postgres_exporter.exe redis_exporter.exe; do
	path="$out_dir/$artifact"
	[[ -s "$path" ]] || fail "$artifact is missing or empty"
	version_output=$(GOTOOLCHAIN=$legacy_go go version -m "$path")
	first_line=${version_output%%$'\n'*}
	[[ "$first_line" == *"$legacy_go"* ]] || fail "$artifact was not built with $legacy_go: $first_line"
	pe_version=$(pe_subsystem_version "$path")
	[[ "$pe_version" == "6.1" ]] || fail "$artifact PE subsystem version $pe_version, want 6.1"
	echo "ok: $artifact ($(wc -c <"$path") bytes) built with $legacy_go, PE $pe_version"
done

cd "$repo_root"
go test -tags edge_legacy ./internal/edgeagent/plugins -run TestActiveProfileLegacyTag -v

bash "$repo_root/tools/build-legacy-otelcol.sh" linux-amd64 "$out_dir/otelcol-legacy-linux"
legacy_test_output=$(NEXUS_HILBERT_TEST_LEGACY_OTELCOL_BINARY="$out_dir/otelcol-legacy-linux" \
	go test ./internal/edgeagent/plugins/logs ./internal/edgeagent/plugins/traces \
	-run 'TestLegacy(RenderedConfigsAcceptedByCollector|CollectorStarts)$' -count=1 -v 2>&1) || {
	printf '%s\n' "$legacy_test_output" >&2
	fail "legacy collector config/startup tests failed"
}
printf '%s\n' "$legacy_test_output"
grep -q -- '--- PASS: TestLegacyRenderedConfigsAcceptedByCollector' <<<"$legacy_test_output" \
	|| fail "legacy collector validate test did not run/pass"
grep -q -- '--- PASS: TestLegacyCollectorStarts' <<<"$legacy_test_output" \
	|| fail "legacy collector startup smoke test did not run/pass"
if grep -q -- '--- SKIP: TestLegacy' <<<"$legacy_test_output"; then
	fail "legacy collector tests were skipped"
fi

echo "PASS: legacy Windows binaries and plugins built with $legacy_go, configs validated"
