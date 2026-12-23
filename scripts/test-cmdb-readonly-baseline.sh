#!/usr/bin/env bash
# Hermetic test for scripts/cmdb-readonly-baseline.sh. Stubs the CMDB binary to
# verify exact flags (including --skip-migrations), JSON validation, failure
# recording, and that all commands still run after one fails.
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
baseline_script="$repo_root/scripts/cmdb-readonly-baseline.sh"
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

fail() {
    printf 'cmdb-readonly-baseline test failed: %s\n' "$*" >&2
    exit 1
}

[[ -x "$baseline_script" ]] || fail "missing executable $baseline_script"

fake_bin="$tmp_dir/fake-nexus-hilbert-cmdb"
call_log="$tmp_dir/calls.log"
cat > "$fake_bin" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "${FAKE_CALL_LOG:?}"
mode=${FAKE_MODE:-ok}
case "$mode" in
    ok)
        printf '{"ok":true}\n'
        ;;
    fail-one)
        printf '{"ok":true}\n'
        if [[ "$*" == *"--quality-report"* ]]; then
            echo "simulated quality failure" >&2
            exit 1
        fi
        ;;
    invalid-json)
        printf 'not json\n'
        ;;
    *)
        echo "unknown FAKE_MODE=$mode" >&2
        exit 2
        ;;
esac
FAKE
chmod +x "$fake_bin"
: > "$call_log"

FAKE_CALL_LOG="$call_log" bash "$baseline_script" \
    --bin "$fake_bin" --output-dir "$tmp_dir/out" --older-than 12h \
    > "$tmp_dir/stdout" 2> "$tmp_dir/stderr" || fail "baseline script failed in ok mode"

for name in schema-compatibility quality-report quality-findings host-mapping-plan short-lived-sweep-dry-run; do
    [[ -s "$tmp_dir/out/$name.json" ]] || fail "missing JSON output $name"
    [[ -f "$tmp_dir/out/$name.stderr.log" ]] || fail "missing stderr log $name"
done
grep -Fq "schema-compatibility	exit=0	json=valid" "$tmp_dir/out/summary.tsv" \
    || fail "schema summary missing or wrong"
grep -Fq "short-lived-sweep-dry-run	exit=0	json=valid" "$tmp_dir/out/summary.tsv" \
    || fail "sweep summary missing or wrong"

for expected in \
    "--check-schema-compatibility --skip-migrations" \
    "--quality-report --skip-migrations" \
    "--quality-findings --skip-migrations" \
    "--plan-host-mapping --skip-migrations" \
    "--sweep-short-lived --dry-run --skip-migrations --older-than 12h"; do
    grep -Fxq -- "$expected" "$call_log" || fail "missing invocation: $expected"
done
[[ $(wc -l < "$call_log") -eq 5 ]] || fail "expected exactly 5 invocations"

# A failing command must still emit valid JSON, continue remaining commands and
# make the overall exit non-zero.
: > "$call_log"
set +e
FAKE_CALL_LOG="$call_log" FAKE_MODE=fail-one bash "$baseline_script" \
    --bin "$fake_bin" --output-dir "$tmp_dir/fail-out" \
    > "$tmp_dir/fail.stdout" 2> "$tmp_dir/fail.stderr"
rc=$?
set -e
[[ $rc -ne 0 ]] || fail "baseline script should fail when a command exits non-zero"
grep -Fq "quality-report	exit=1	json=valid" "$tmp_dir/fail-out/summary.tsv" \
    || fail "failed command was not recorded in summary"
[[ $(wc -l < "$call_log") -eq 5 ]] || fail "baseline stopped after a failed command"

# Invalid JSON stdout must be rejected even when the command exits zero.
set +e
FAKE_CALL_LOG="$call_log" FAKE_MODE=invalid-json bash "$baseline_script" \
    --bin "$fake_bin" --output-dir "$tmp_dir/invalid-out" \
    > "$tmp_dir/invalid.stdout" 2> "$tmp_dir/invalid.stderr"
rc=$?
set -e
[[ $rc -ne 0 ]] || fail "baseline script should reject invalid JSON stdout"
grep -Fq "schema-compatibility	exit=0	json=invalid" "$tmp_dir/invalid-out/summary.tsv" \
    || fail "invalid JSON was not recorded"

# Required option and unknown option behavior.
set +e
bash "$baseline_script" --bin "$fake_bin" >/dev/null 2> "$tmp_dir/missing.err"
rc=$?
set -e
[[ $rc -ne 0 ]] || fail "baseline script accepted missing --output-dir"
grep -Fq -- "--output-dir is required" "$tmp_dir/missing.err" || fail "missing --output-dir error was not reported"

set +e
bash "$baseline_script" --bin "$fake_bin" --output-dir "$tmp_dir/u" --bogus >/dev/null 2> "$tmp_dir/unknown.err"
rc=$?
set -e
[[ $rc -ne 0 ]] || fail "baseline script accepted unknown argument"
grep -Fq "unknown argument" "$tmp_dir/unknown.err" || fail "unknown argument error was not reported"

bash "$baseline_script" --help >/dev/null || fail "--help failed"

printf 'cmdb-readonly-baseline test passed\n'
