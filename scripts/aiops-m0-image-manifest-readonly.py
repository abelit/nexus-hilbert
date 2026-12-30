#!/usr/bin/env python3
"""Collect sanitized running image tag/digest manifest for G-17 evidence.

Reads only Kubernetes pod metadata/status and public manager/Morse health/version
endpoints via kubectl service proxy. Never reads Secret/env values, image registry
credentials, or raw pod specs. Digest-to-commit verification is explicitly marked
unproven unless an external CI/registry source is supplied later.
"""
import argparse
import datetime
import json
import pathlib
import re
import subprocess
import sys

NAMESPACE = "cgzair-aiops"
MANAGER_SERVICE = "nexus-hilbert-manager:8080"
MORSE_SERVICE = "nexus-morse:8062"
DEFAULT_OUT = "docs/superpowers/evidence/m1.5/g-17-image-manifest.json"
SAFE_NAME_RE = re.compile(r"^[A-Za-z0-9_.:-]{1,253}$")
DIGEST_RE = re.compile(r"sha256:[0-9a-f]{64}")


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def safe_name(value):
    if isinstance(value, str) and SAFE_NAME_RE.fullmatch(value):
        return value
    if value is None:
        return None
    return "<other>"


def split_image(image):
    image = image if isinstance(image, str) else ""
    digest = None
    tag = None
    if "@" in image:
        base, digest_part = image.split("@", 1)
        if DIGEST_RE.fullmatch(digest_part):
            digest = digest_part
        image = base
    last = image.rsplit("/", 1)[-1]
    if ":" in last:
        tag = last.rsplit(":", 1)[1]
    return tag, digest


def get_json(args, timeout=25):
    proc = subprocess.run(["kubectl", *args, "-o", "json"], capture_output=True, text=True, timeout=timeout)
    if proc.returncode != 0:
        return None, (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl failed")[:180]
    try:
        return json.loads(proc.stdout), None
    except json.JSONDecodeError as exc:
        return None, str(exc)[:150]


def raw_get(path, timeout=15):
    proc = subprocess.run(["kubectl", "get", "--raw", path], capture_output=True, text=True, timeout=timeout)
    if proc.returncode != 0:
        return None, (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl raw get failed")[:180]
    return proc.stdout, None


def collect_pods():
    data, err = get_json(["get", "pods", "-n", NAMESPACE])
    if err:
        return {"error": err}
    rows = []
    for pod in data.get("items", []):
        meta = pod.get("metadata") or {}
        spec = pod.get("spec") or {}
        status = pod.get("status") or {}
        statuses = {c.get("name"): c for c in (status.get("containerStatuses") or []) + (status.get("initContainerStatuses") or []) if isinstance(c, dict)}
        containers = []
        for c in (spec.get("containers") or []) + (spec.get("initContainers") or []):
            if not isinstance(c, dict):
                continue
            name = c.get("name")
            image = c.get("image")
            tag, spec_digest = split_image(image)
            cs = statuses.get(name) or {}
            image_id = cs.get("imageID") if isinstance(cs.get("imageID"), str) else ""
            digest_match = DIGEST_RE.search(image_id)
            running_digest = digest_match.group(0) if digest_match else spec_digest
            state = cs.get("state") if isinstance(cs.get("state"), dict) else {}
            running = state.get("running") if isinstance(state.get("running"), dict) else {}
            containers.append({
                "container": safe_name(name),
                "image_repository_path": (image.rsplit(":", 1)[0] if image and not image.endswith(":" + str(tag)) else (image or ""))[:160] if isinstance(image, str) else None,
                "tag": safe_name(tag) if tag else None,
                "digest": running_digest,
                "ready": cs.get("ready") if isinstance(cs.get("ready"), bool) else None,
                "restart_count": cs.get("restartCount") if isinstance(cs.get("restartCount"), int) else None,
                "started_at": running.get("startedAt") if isinstance(running.get("startedAt"), str) else None,
            })
        rows.append({
            "pod": safe_name(meta.get("name")),
            "phase": status.get("phase"),
            "pod_started_at": status.get("startTime") if isinstance(status.get("startTime"), str) else None,
            "containers": containers,
        })
    return {"count": len(rows), "pods": sorted(rows, key=lambda r: str(r.get("pod")))}


def collect_manager_health():
    out = {}
    for key, path in (("healthz", "/healthz"), ("readyz", "/readyz")):
        raw, err = raw_get(f"/api/v1/namespaces/{NAMESPACE}/services/{MANAGER_SERVICE}/proxy{path}")
        out[key] = {"ok": not err and raw.strip() in ("ok", "ready", '{"status":"ok"}', '{"status":"ready"}') , "body": raw.strip()[:80] if not err else None}
        if err:
            out[key]["error"] = err
    return out


def collect_morse_http():
    out = {}
    for key, path in (("healthy", "/api/v1/healthy"), ("version", "/api/v1/version")):
        raw, err = raw_get(f"/api/v1/namespaces/{NAMESPACE}/services/{MORSE_SERVICE}/proxy{path}")
        if err:
            out[key] = {"error": err}
            continue
        try:
            body = json.loads(raw)
        except json.JSONDecodeError:
            out[key] = {"error": "non_json_response"}
            continue
        out[key] = {"status": body.get("status") if key == "healthy" else None, "version": body.get("version") if key == "version" else None}
    return out


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", default=DEFAULT_OUT)
    args = parser.parse_args()
    result = {
        "ok": True,
        "schema": "aiops-m0-image-manifest/v1",
        "data_classification": "live-readonly-sanitized-kubernetes-metadata",
        "collected_at_utc": utc_now(),
        "method": "read-only kubectl pod metadata/status + manager/Morse service proxy health/version; no Secret/env/registry credentials; digest-to-commit verification not performed",
        "limitations": [
            "Digest-to-git-commit mapping requires CI build records/registry provenance or owner confirmation; this manifest cannot prove it.",
            "Current running digest is recorded as a future rollback baseline only; historical rollback image pullability is not verified.",
            "Image repository paths are sanitized/truncated to avoid credential-bearing references; tags/digests are exact as reported by pod status.",
        ],
        "pods": collect_pods(),
        "manager_health": collect_manager_health(),
        "morse_http": collect_morse_http(),
        "provenance": {
            "digest_to_commit_verified": False,
            "morse_version_identity_verified": False,
            "note": "Needs CI/registry owner evidence and Morse owner release/tag confirmation before G-17 can close.",
        },
    }
    out_path = pathlib.Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"ok": True, "out": str(out_path), "pods": result["pods"].get("count")}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
