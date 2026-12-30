#!/usr/bin/env python3
"""Collect sanitized manager HTTP route/status aggregate metrics (G-21 baseline).

Reads only the manager /metrics endpoint through kubectl service proxy. Outputs
only allowlisted method/route/status sums and presence of low-cardinality
families; no user identifiers, emails, URLs, request payloads or raw labels.
"""
import argparse
import collections
import datetime
import json
import pathlib
import re
import subprocess
import sys

NAMESPACE = "cgzair-aiops"
MANAGER_SERVICE = "nexus-hilbert-manager:9100"
DEFAULT_OUT = "docs/superpowers/evidence/m1.5/g-21-manager-http-routes.json"
SAFE_ROUTE_RE = re.compile(r"^/[A-Za-z0-9_/:.-]{1,120}$")
SAFE_NAME_RE = re.compile(r"^[A-Za-z0-9_.:-]{1,64}$")
METRIC_FAMILIES = (
    "nexus_hilbert_http_requests_total",
    "nexus_hilbert_alertmanager_webhook_requests_total",
    "nexus_hilbert_alertmanager_webhook_auth_failures_total",
    "nexus_hilbert_alertmanager_webhook_alerts_total",
)


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def parse_labels(text):
    labels = {}
    for key, value in re.findall(r'(\w+)="((?:[^"\\]|\\.)*)"', text):
        labels[key] = value
    return labels


def safe_name(value):
    if isinstance(value, str) and SAFE_NAME_RE.fullmatch(value):
        return value
    if value is None:
        return None
    return "<other>"


def safe_route(value):
    if isinstance(value, str) and SAFE_ROUTE_RE.fullmatch(value):
        return value
    return "<other>"


def aggregate_http_requests(lines):
    totals = collections.Counter()
    by_status = collections.Counter()
    by_method = collections.Counter()
    other_label_keys = collections.Counter()
    malformed = 0
    for line in lines:
        line = line.strip()
        if not line.startswith("nexus_hilbert_http_requests_total{"):
            continue
        match = re.match(r"^nexus_hilbert_http_requests_total\{([^}]*)\}\s+([0-9.eE+-]+)$", line)
        if not match:
            malformed += 1
            continue
        labels = parse_labels(match.group(1))
        for key in labels:
            if key not in ("method", "route", "status"):
                other_label_keys[key] += 1
        try:
            value = float(match.group(2))
        except ValueError:
            malformed += 1
            continue
        method = safe_name(labels.get("method")) or "<missing>"
        route = safe_route(labels.get("route"))
        status = safe_name(labels.get("status")) or "<missing>"
        key = (method, route, status)
        totals[key] += value
        by_status[status] += value
        by_method[method] += value
    rows = [
        {"method": method, "route": route, "status": status, "value": round(value, 3)}
        for (method, route, status), value in sorted(totals.items())
    ]
    return {
        "series_count": len(rows),
        "rows": rows,
        "by_status_class": {k: round(v, 3) for k, v in sorted(by_status.items())},
        "by_method": {k: round(v, 3) for k, v in sorted(by_method.items())},
        "series_with_other_label_keys_count": sum(1 for _ in other_label_keys) if not other_label_keys else sum(other_label_keys.values()),
        "malformed_metric_lines": malformed,
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", default=DEFAULT_OUT)
    args = parser.parse_args()
    raw_path = f"/api/v1/namespaces/{NAMESPACE}/services/{MANAGER_SERVICE}/proxy/metrics"
    proc = subprocess.run(["kubectl", "get", "--raw", raw_path], capture_output=True, text=True, timeout=25)
    result = {
        "schema": "aiops-m0-manager-metrics-readonly/v1",
        "data_classification": "live-readonly-sanitized-manager-metrics",
        "collected_at_utc": utc_now(),
        "method": "read-only kubectl get --raw manager /metrics proxy; only allowlisted route/status/method sums and metric-family presence stored; no raw request payloads/PII/URLs",
        "limitations": [
            "Route/status values are lifetime counters for the running manager process; they are not a time-windowed error root cause.",
            "The running manager image may predate M1.4 webhook metrics; family presence is recorded explicitly.",
        ],
    }
    if proc.returncode != 0:
        result["ok"] = False
        result["error"] = (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl raw get failed")[:180]
    else:
        lines = proc.stdout.splitlines()
        result["ok"] = True
        result["http_requests_total"] = aggregate_http_requests(lines)
        family_present = {name: any(line.startswith(name + "{") or line.startswith(name + " ") for line in lines) for name in METRIC_FAMILIES}
        result["metric_family_present"] = family_present
        result["alert_events_total_line_count"] = sum(1 for line in lines if line.startswith("alert_events_total"))
    out_path = pathlib.Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"ok": result.get("ok"), "out": str(out_path), "series": result.get("http_requests_total", {}).get("series_count")}, ensure_ascii=False))
    return 0 if result.get("ok") else 1


if __name__ == "__main__":
    sys.exit(main())
