#!/usr/bin/env bash
# Fixture test for publish/sync release assets using fake gh/aws CLIs.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PUBLISH="$SCRIPT_DIR/publish-release-assets.sh"
BUILD="$SCRIPT_DIR/build-release-manifest.sh"
SYNC="$SCRIPT_DIR/sync-release-assets.sh"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/publish-assets.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"

cat >"$tmp/bin/gh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
echo "gh $*" >>"$FAKE_LOG"
case "$1 $2" in
  "release view"|"release create"|"release upload") exit 0 ;;
  "release download")
    dir=""; pattern=""
    shift 2
    while (( $# > 0 )); do
      case "$1" in
        --dir) dir=$2; shift 2 ;;
        --pattern) pattern=$2; shift 2 ;;
        --repo) shift 2 ;;
        *) shift ;;
      esac
    done
    if [[ -n "${FAKE_GH_SOURCE:-}" ]]; then
      cp "$FAKE_GH_SOURCE/$pattern" "$dir/"
    fi
    exit 0
    ;;
esac
exit 0
EOF

cat >"$tmp/bin/aws" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
echo "aws $*" >>"$FAKE_LOG"
if [[ "$1 $2" == "s3api head-object" ]]; then
  [[ "${FAKE_AWS_EXISTS:-0}" == 1 ]] && exit 0
  exit 254
fi
if [[ "$1 $2" == "s3 cp" ]]; then
  src=$3; dst=$4
  if [[ "$src" == s3://* && -n "${FAKE_AWS_REMOTE_DIR:-}" ]]; then
    cp "$FAKE_AWS_REMOTE_DIR/$(basename "$src")" "$dst"
  fi
  exit 0
fi
exit 0
EOF

chmod +x "$tmp/bin/gh" "$tmp/bin/aws"

payload="$tmp/payload.bin"
printf 'hello\n' >"$payload"
(
  cd "$tmp"
  sha256sum payload.bin >payload.bin.sha256
)

export FAKE_LOG="$tmp/log"
export PATH="$tmp/bin:$PATH"
export GITHUB_REPOSITORY=abelit/nexus-hilbert
export RELEASE_S3_ENDPOINT=http://rustfs:9000
export RELEASE_S3_ACCESS_KEY=test
export RELEASE_S3_SECRET_KEY=test

: >"$FAKE_LOG"
bash "$PUBLISH" --target github --tag v1 "$payload"
grep -q "release upload v1 .*payload.bin" "$FAKE_LOG"
grep -q "release upload v1 .*payload.bin.sha256" "$FAKE_LOG"

: >"$FAKE_LOG"
bash "$PUBLISH" --target rustfs --tag v1 "$payload"
grep -q "s3 cp $payload s3://nexus-hilbert-release/edge/v1/payload.bin" "$FAKE_LOG"
grep -q "s3 cp $payload.sha256 s3://nexus-hilbert-release/edge/v1/payload.bin.sha256" "$FAKE_LOG"

: >"$FAKE_LOG"
out=$(FAKE_AWS_EXISTS=1 FAKE_AWS_REMOTE_DIR="$tmp" bash "$PUBLISH" --target rustfs --tag v1 "$payload")
grep -q 'skip (same sha)' <<<"$out"
if grep -q "s3 cp $payload s3://" "$FAKE_LOG"; then
  echo "publish-assets test: same-content payload was uploaded again" >&2
  exit 1
fi

mkdir -p "$tmp/diff"
printf 'different\n' >"$tmp/diff/payload.bin"
cp "$tmp/payload.bin.sha256" "$tmp/diff/payload.bin.sha256"
: >"$FAKE_LOG"
if FAKE_AWS_EXISTS=1 FAKE_AWS_REMOTE_DIR="$tmp/diff" bash "$PUBLISH" --target rustfs --tag v1 "$payload" >/dev/null 2>&1; then
  echo "publish-assets test: different-content overwrite was allowed" >&2
  exit 1
fi

src="$tmp/src"
mkdir -p "$src"
cp "$payload" "$src/payload.bin"
(
  cd "$src"
  sha256sum payload.bin >payload.bin.sha256
)
bash "$BUILD" "$src" v1 >/dev/null
export FAKE_GH_SOURCE="$src"

: >"$FAKE_LOG"
bash "$SYNC" --from github --tag v1 --to rustfs
grep -q "release download v1 .*release-manifest.json" "$FAKE_LOG"
grep -q "s3 cp .*payload.bin s3://nexus-hilbert-release/edge/v1/payload.bin" "$FAKE_LOG"

echo "publish-release-assets tests passed"
