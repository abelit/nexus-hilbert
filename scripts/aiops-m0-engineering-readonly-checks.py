#!/usr/bin/env python3
"""Collect local read-only engineering check metadata for G-22 review.

Does not commit/push, access network, read .env/Secret files, or run destructive
commands. Summarizes git workspace state, local tool availability, CI workflow
coverage keywords, and the latest local prep-check result marker.
"""
import argparse
import datetime
import json
import pathlib
import re
import shutil
import subprocess
import sys

DEFAULT_OUT = "docs/superpowers/evidence/m1.5/g-22-engineering-checks.json"
TOOLS = ["buf", "protoc-gen-go", "golangci-lint", "go-arch-lint", "govulncheck", "trivy", "syft", "gh", "helm", "kubectl"]
CI_KEYWORDS = ["govulncheck", "trivy", "grype", "syft", "dependency-review", "sbom", "vulnerability"]


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def run(args, timeout=20):
    proc = subprocess.run(args, capture_output=True, text=True, timeout=timeout)
    return proc.returncode, proc.stdout.strip(), proc.stderr.strip()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", default=DEFAULT_OUT)
    args = parser.parse_args()
    out = {
        "ok": True,
        "schema": "aiops-m0-engineering-readonly-checks/v1",
        "data_classification": "local-readonly-code-metadata",
        "collected_at_utc": utc_now(),
        "method": "local git/tool/workflow metadata inspection only; no commit/push/network/Secret/docs payload values",
        "limitations": [
            "Local workspace state is not a PR/CI result.",
            "Workflow keyword scan is presence-only and does not prove CI execution or pass status.",
            "Tool presence reflects this workstation only; missing tools are not marked as passing checks.",
        ],
    }
    rc, branch, _ = run(["git", "rev-parse", "--abbrev-ref", "HEAD"])
    out["git"] = {"branch": branch if rc == 0 else None}
    rc, head, _ = run(["git", "rev-parse", "HEAD"])
    out["git"]["head"] = head if rc == 0 else None
    rc, main_sha, _ = run(["git", "rev-parse", "origin/main"])
    out["git"]["origin_main"] = main_sha if rc == 0 else None
    out["git"]["head_equals_origin_main"] = bool(out["git"]["head"] and out["git"]["origin_main"] and out["git"]["head"] == out["git"]["origin_main"])
    rc, status, _ = run(["git", "status", "--porcelain"])
    lines = [l for l in status.splitlines() if l.strip()] if rc == 0 else []
    out["git"]["modified_count"] = sum(1 for l in lines if not l.startswith("??"))
    out["git"]["untracked_count"] = sum(1 for l in lines if l.startswith("??"))
    rc, diffcheck, _ = run(["git", "diff", "--check"])
    out["git"]["diff_check_passed"] = rc == 0
    out["tools"] = {tool: bool(shutil.which(tool)) for tool in TOOLS}
    workflow_dir = pathlib.Path(".github/workflows")
    workflow_hits = {}
    if workflow_dir.is_dir():
        for path in sorted(workflow_dir.glob("*.y*ml")):
            try:
                text = path.read_text(encoding="utf-8")
            except Exception:
                continue
            hits = sorted(kw for kw in CI_KEYWORDS if re.search(re.escape(kw), text, re.I))
            if hits:
                workflow_hits[path.name] = hits
    out["ci_workflow_keyword_hits"] = workflow_hits
    out["g22_gaps"] = [
        "PR not created; no remote CI result for this branch",
        "govulncheck/dependency/image vulnerability scan/SBOM execution evidence not present in local workspace",
        "make proto not run in this environment; manager/alert/v1/alert.proto requires buf --path lint",
        "go-arch-lint/golangci-lint/buf tools may be missing locally; record actual availability above",
    ]
    out_path = pathlib.Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(out, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"ok": True, "out": str(out_path), "git": out["git"], "tools": out["tools"]}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
