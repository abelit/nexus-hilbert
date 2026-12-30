#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
script="$repo_root/deploy/kubernetes/nexus-hilbert/manifests/shadow-webhook-secret.sh"
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT
mkdir -p "$tmp_dir/bin"
cat >"$tmp_dir/bin/kubectl" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$@" >"$CAPTURE_ARGS"
while [[ $# -gt 0 ]]; do
  if [[ "$1" == "--patch-file" ]]; then
    cp "$2" "$CAPTURE_PATCH"
    shift 2
    continue
  fi
  shift
done
FAKE
chmod +x "$tmp_dir/bin/kubectl"
export PATH="$tmp_dir/bin:$PATH"
export CAPTURE_ARGS="$tmp_dir/args.txt"
export CAPTURE_PATCH="$tmp_dir/patch.json"

printf '%s' 'current-secret-token-123' >"$tmp_dir/token"
printf '%s' 'previous-secret-token-456' >"$tmp_dir/previous"

out=$("$script" --token-file "$tmp_dir/token" --previous-file "$tmp_dir/previous")
if [[ "$out" == *"current-secret-token-123"* || "$out" == *"previous-secret-token-456"* ]]; then
  echo "script leaked token value in output" >&2
  exit 1
fi
grep -Fq -- '-n' "$CAPTURE_ARGS"
grep -Fxq 'cgzair-aiops' "$CAPTURE_ARGS"
grep -Fxq 'patch' "$CAPTURE_ARGS"
grep -Fxq 'secret' "$CAPTURE_ARGS"
grep -Fxq 'nexus-hilbert-secrets' "$CAPTURE_ARGS"
python3 - "$CAPTURE_PATCH" <<'PY'
import base64, json, sys
patch=json.load(open(sys.argv[1]))
data=patch["data"]
assert base64.b64decode(data["NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN"]).decode()=="current-secret-token-123"
assert base64.b64decode(data["NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS"]).decode()=="previous-secret-token-456"
PY

# Setting a new token without previous-file clears the previous key.
out=$("$script" --token-file "$tmp_dir/token")
if [[ "$out" == *"current-secret-token-123"* ]]; then
  echo "script leaked token value in output" >&2
  exit 1
fi
python3 - "$CAPTURE_PATCH" <<'PY'
import base64, json, sys
data=json.load(open(sys.argv[1]))["data"]
assert base64.b64decode(data["NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN"]).decode()=="current-secret-token-123"
assert data["NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS"] is None
PY

# Rotation step 2 clears only the previous key even if an old env token lingers.
NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN='leftover-env-token' "$script" --clear-previous >/dev/null
python3 - "$CAPTURE_PATCH" <<'PY'
import json, sys
data=json.load(open(sys.argv[1]))["data"]
assert list(data.keys())==["NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS"]
assert data["NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS"] is None
PY

# Disable clears both keys and ignores unrelated token environment variables.
NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN='leftover-env-token' "$script" --disable >/dev/null
python3 - "$CAPTURE_PATCH" <<'PY'
import json, sys
data=json.load(open(sys.argv[1]))["data"]
assert data["NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN"] is None
assert data["NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS"] is None
PY

# Previous token alone is rejected.
if NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN='' NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS='old-token' "$script" >/dev/null 2>"$tmp_dir/err"; then
  echo "previous-only token update unexpectedly succeeded" >&2
  exit 1
fi
grep -Fq 'previous token requires a current token' "$tmp_dir/err"
echo "shadow-webhook-secret tests passed"
