#!/usr/bin/env bash
# Collect a strictly read-only CMDB baseline: schema compatibility, data-quality
# snapshot and findings, legacy host mapping plan, and a short-lived instance
# sweep preview.
#
# Every command runs with --skip-migrations, so the process does not execute
# AutoMigrate/backfill or take the migration lock. The target database must
# already have current schema and the caller must use read-only credentials.
# JSON stdout is validated as a single object; stderr is captured per command.
set -euo pipefail
umask 077

usage() {
    cat <<'USAGE'
usage: cmdb-readonly-baseline.sh --output-dir <dir> [options]

  --bin <path>         CMDB binary (default: <repo>/bin/nexus-hilbert-cmdb)
  --output-dir <dir>   directory for JSON outputs (required)
  --older-than <dur>   service_instance TTL for sweep dry-run (default: 24h)
  -h, --help           show this help

Database connection settings come from NEXUS_HILBERT_DB_* environment
variables (for example NEXUS_HILBERT_DB_DSN for MySQL). The script runs:

  --check-schema-compatibility --skip-migrations
  --quality-report             --skip-migrations
  --quality-findings           --skip-migrations
  --plan-host-mapping          --skip-migrations
  --sweep-short-lived --dry-run --skip-migrations --older-than <dur>

Outputs are JSON files plus per-command .stderr.log and summary.tsv under
--output-dir. The script exits non-zero if any command exits non-zero or emits
invalid JSON. Host names/IPs/owners may appear in the outputs; keep the
directory private.
USAGE
}

die() {
    printf '[cmdb-readonly-baseline] error: %s\n' "$*" >&2
    exit 1
}

log() {
    printf '[cmdb-readonly-baseline] %s\n' "$*" >&2
}

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd "$script_dir/.." && pwd)
bin="$repo_root/bin/nexus-hilbert-cmdb"
output_dir=
older_than=24h

while (( $# > 0 )); do
    case "$1" in
        --bin)
            [[ $# -ge 2 ]] || die "--bin requires a value"
            bin=$2
            shift 2
            ;;
        --output-dir)
            [[ $# -ge 2 ]] || die "--output-dir requires a value"
            output_dir=$2
            shift 2
            ;;
        --older-than)
            [[ $# -ge 2 ]] || die "--older-than requires a value"
            older_than=$2
            shift 2
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            die "unknown argument: $1 (try --help)"
            ;;
    esac
done

[[ -n "$output_dir" ]] || die "--output-dir is required"
[[ -x "$bin" ]] || die "CMDB binary is not executable: $bin (run make build-nexus-hilbert-cmdb or pass --bin)"
command -v python3 >/dev/null 2>&1 || die "python3 is required for JSON validation"
if [[ -z "${NEXUS_HILBERT_DB_DSN:-}" && -z "${NEXUS_HILBERT_DB_PATH:-}" ]]; then
    log "warning: neither NEXUS_HILBERT_DB_DSN nor NEXUS_HILBERT_DB_PATH is set; config defaults will be used"
fi

mkdir -p "$output_dir"
output_dir=$(cd "$output_dir" && pwd)
summary="$output_dir/summary.tsv"
: > "$summary"
overall=0

run_one() {
    local name=$1
    shift
    local json="$output_dir/$name.json"
    local err="$output_dir/$name.stderr.log"
    local rc=0
    "$bin" "$@" >"$json" 2>"$err" || rc=$?

    local json_status=invalid
    if python3 -I -c 'import json,sys; data=json.load(open(sys.argv[1], encoding="utf-8")); raise SystemExit(0 if isinstance(data, dict) else 1)' "$json" 2>/dev/null; then
        json_status=valid
    fi
    local line
    line=$(printf '%s\texit=%d\tjson=%s\tfile=%s.json' "$name" "$rc" "$json_status" "$name")
    printf '%s\n' "$line" | tee -a "$summary"
    if (( rc != 0 )) || [[ "$json_status" != "valid" ]]; then
        overall=1
    fi
}

run_one schema-compatibility --check-schema-compatibility --skip-migrations
run_one quality-report --quality-report --skip-migrations
run_one quality-findings --quality-findings --skip-migrations
run_one host-mapping-plan --plan-host-mapping --skip-migrations
run_one short-lived-sweep-dry-run --sweep-short-lived --dry-run --skip-migrations --older-than "$older_than"

if (( overall != 0 )); then
    log "baseline completed with failures; see $summary"
else
    log "baseline completed; outputs in $output_dir"
fi
exit "$overall"
