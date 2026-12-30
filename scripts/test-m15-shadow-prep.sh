#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

go test ./tools/aiops-route-compare ./internal/manager/biz/alert/ingest \
  ./internal/manager/data/alert/store ./internal/manager/service/alert \
  ./internal/manager/server/alert ./internal/pkg/config

python3 -I scripts/test-aiops-m0-evidence-tools.py
bash scripts/test-shadow-webhook-secret.sh
bash -n deploy/kubernetes/nexus-hilbert/manifests/create-secrets.sh \
  deploy/kubernetes/nexus-hilbert/manifests/shadow-webhook-secret.sh

kubectl kustomize deploy/kubernetes/nexus-hilbert/manifests >"$tmp_dir/raw.yaml"
grep -Fq 'NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MODE: shadow' "$tmp_dir/raw.yaml"
grep -Fq 'NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ORIGIN_ID: kps-alertmanager' "$tmp_dir/raw.yaml"
grep -Fq 'key: NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN' "$tmp_dir/raw.yaml"
test "$(grep -c 'optional: true' "$tmp_dir/raw.yaml")" -ge 3
if awk 'BEGIN{c=0} /^kind: ConfigMap/{c=1} /^---/{if(c) exit} c{print}' \
  deploy/kubernetes/nexus-hilbert/manifests/manager.yaml | grep -Eq '^  NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN:'; then
  echo "webhook token must not appear in ConfigMap data" >&2
  exit 1
fi

if command -v helm >/dev/null 2>&1; then
  helm template nexus-hilbert deploy/kubernetes/nexus-hilbert >"$tmp_dir/helm-default.yaml"
  if grep -Fq 'NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN' "$tmp_dir/helm-default.yaml"; then
    echo "default Helm render must not inject webhook token env" >&2
    exit 1
  fi
  helm template nexus-hilbert deploy/kubernetes/nexus-hilbert \
    --set secrets.alertmanagerWebhookToken=test-token >"$tmp_dir/helm-token.yaml"
  grep -Fq 'NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN' "$tmp_dir/helm-token.yaml"
  helm template nexus-hilbert deploy/kubernetes/nexus-hilbert \
    --set secrets.existingSecret=my-secret >"$tmp_dir/helm-existing.yaml"
  grep -Fq 'optional: true' "$tmp_dir/helm-existing.yaml"
fi

go run ./tools/aiops-route-compare \
  --config docs/superpowers/specs/2026-12-30-aiops-m0-route-config-sanitized.yaml \
  --replay docs/superpowers/specs/2026-12-30-aiops-m0-replay-rule-matrix.json \
  --out "$tmp_dir/replay.json"
go run ./tools/aiops-route-compare \
  --config docs/superpowers/specs/2026-12-30-aiops-m0-route-config-sanitized.yaml \
  --route-hit-set docs/superpowers/specs/2026-12-30-aiops-m0-route-hit-set.csv \
  --out "$tmp_dir/grid.json"
python3 - "$tmp_dir/replay.json" "$tmp_dir/grid.json" <<'PY'
import json, sys
for path in sys.argv[1:]:
    report = json.load(open(path))
    assert report["violations"] == [], (path, report["violations"])
    assert all(report["invariants"].values()), (path, report["invariants"])
    summary = report["route_compare"]["summary"]
    assert summary["original_receiver_changes"] == 0
    assert summary["original_grouping_changes"] == 0
    assert summary["baseline_receiver_mismatches"] == 0
    assert summary["baseline_route_index_mismatches"] == 0
PY
python3 - docs/superpowers/evidence/m1.5/m1.5-evidence-manifest.json <<'PY'
import hashlib, json, sys
manifest = json.load(open(sys.argv[1]))
assert manifest["status"] == "blocked"
assert manifest["live_actions_authorized"] is False
for key in ("offline_prep", "live_readonly_evidence", "local_evidence"):
    for item in manifest.get(key, []):
        digest = hashlib.sha256(open(item["path"], "rb").read()).hexdigest()
        assert digest == item["sha256"], (item["path"], digest, item["sha256"])
PY
echo "m1.5 offline shadow preparation checks passed"
