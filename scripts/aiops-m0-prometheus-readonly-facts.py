#!/usr/bin/env python3
"""Collect sanitized read-only Prometheus facts for G-05/G-06 evidence.

Reads only Prometheus HTTP API through kubectl service proxy:
- alert/recording rule split and health;
- PromQL aggregates proving duplicate node_load1 sources without emitting
  instance/device_id values;
- job-level target counts and allowlisted label-presence counts;
- bounded recording/alert rule evaluation failure counts.
Never writes configs/rules, never outputs instance/URL/label values outside a
small allowlist, and never reads Secrets.
"""
import argparse
import collections
import datetime
import json
import pathlib
import re
import subprocess
import sys
import urllib.parse

NAMESPACE = "cgzair-aiops"
PROM_SERVICE = "kps-kube-prometheus-stack-prometheus:9090"
DEFAULT_OUT = "docs/superpowers/evidence/m1.5/g-05-g-06-prometheus-facts.json"
SAFE_NAME_RE = re.compile(r"^[A-Za-z0-9_.:-]{1,100}$")
ALLOWED_LABEL_PRESENCE = ("cluster", "cluster_uid", "cluster_id", "environment", "source", "prometheus", "ci_mon_alert_enabled", "ci_mon_enabled")


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def safe_name(value):
    if isinstance(value, str) and SAFE_NAME_RE.fullmatch(value):
        return value
    if value is None:
        return None
    return "<other>"


def raw_get(path, timeout=25):
    proc = subprocess.run(["kubectl", "get", "--raw", path], capture_output=True, text=True, timeout=timeout)
    if proc.returncode != 0:
        return None, (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl raw get failed")[:180]
    return proc.stdout, None


def prom_get(path, timeout=25):
    raw, err = raw_get(f"/api/v1/namespaces/{NAMESPACE}/services/{PROM_SERVICE}/proxy{path}", timeout)
    if err:
        return None, err
    try:
        return json.loads(raw), None
    except json.JSONDecodeError as exc:
        return None, str(exc)[:150]


def prom_query(expr):
    data, err = prom_get("/api/v1/query?query=" + urllib.parse.quote(expr))
    if err:
        return None, err
    return data.get("data", {}).get("result", []), None


def scalar(expr):
    result, err = prom_query(expr)
    if err or not result:
        return None, err or "empty result"
    try:
        return float(result[0]["value"][1]), None
    except (KeyError, IndexError, TypeError, ValueError) as exc:
        return None, str(exc)[:120]


def scalar_count(expr):
    """Return 0 for an empty result set (a PromQL count with no matching series)."""
    value, err = scalar(expr)
    if err == "empty result":
        return 0.0, None
    return value, err


def vector_simple(expr, label_keys=("job",)):
    result, err = prom_query(expr)
    if err:
        return {"error": err}
    rows = []
    for item in result or []:
        metric = item.get("metric") or {}
        try:
            value = float(item.get("value", [None, "0"])[1])
        except (TypeError, ValueError):
            continue
        row = {key: (safe_name(metric.get(key)) or "<missing>") for key in label_keys}
        row["value"] = round(value, 3)
        rows.append(row)
    return sorted(rows, key=lambda r: json.dumps(r, sort_keys=True))


def collect_rules():
    out = {}
    for typ in ("alert", "record"):
        data, err = prom_get(f"/api/v1/rules?type={typ}")
        if err:
            out[typ] = {"error": err}
            continue
        groups = data.get("data", {}).get("groups", []) if isinstance(data, dict) else []
        health = collections.Counter()
        rules_total = 0
        unhealthy = []
        group_rows = []
        for group in groups:
            rules = group.get("rules") or []
            rules_total += len(rules)
            group_rows.append({
                "name": safe_name(group.get("name")),
                "file": safe_name(group.get("file")) if isinstance(group.get("file"), str) and group.get("file").startswith("/") else "<omitted>",
                "interval": group.get("interval"),
                "rule_count": len(rules),
                "limit": group.get("limit"),
            })
            for rule in rules:
                h = safe_name(rule.get("health")) or "unknown"
                health[h] += 1
                if h != "ok":
                    last_err = rule.get("lastError") or ""
                    unhealthy.append({
                        "group": safe_name(group.get("name")),
                        "name": safe_name(rule.get("name")),
                        "type": safe_name(rule.get("type")),
                        "health": h,
                        "last_eval_time": rule.get("lastEvaluation"),
                        "last_error_present": bool(last_err),
                        "last_error_length": len(str(last_err)),
                        "last_error_contains_duplicate_series": "duplicate" in str(last_err).lower(),
                        "last_error_contains_many_to_many": "many-to-many" in str(last_err).lower(),
                    })
        out[typ] = {
            "group_count": len(groups),
            "rule_count": rules_total,
            "health_counts": dict(sorted(health.items())),
            "unhealthy_rules": unhealthy,
            "groups": sorted(group_rows, key=lambda g: (str(g["name"]), str(g["file"]))),
        }
    out["combined_rule_count"] = (out.get("alert", {}).get("rule_count") or 0) + (out.get("record", {}).get("rule_count") or 0)
    return out


def collect_system_load_facts():
    facts = {
        "node_load1_series_total": scalar("count(node_load1)"),
        "node_load1_series_by_job": vector_simple("count by (job) (node_load1)"),
        "node_load1_distinct_device_ids_by_job": vector_simple("count by (job) (count by (job, device_id) (node_load1))"),
        "node_load1_jobless_series": scalar('count(node_load1{job=""})'),
        "node_load1_with_job_series": scalar('count(node_load1{job!=""})'),
        "node_load1_with_device_id_series": scalar('count(node_load1{device_id=~".+"})'),
        "node_load1_without_device_id_series": scalar('count(node_load1{device_id=""})'),
    }
    facts["node_uname_info_by_job_series"] = vector_simple("count by (job) (node_uname_info)")
    return facts


def collect_target_label_coverage():
    jobs = vector_simple("count by (job) (up)")
    coverage = {}
    for label in ALLOWED_LABEL_PRESENCE:
        present = vector_simple(f'count by (job) (up{{"{label}"=~".+"}})')
        coverage[label] = {
            "total_targets_with_label": scalar_count(f'count(up{{"{label}"=~".+"}})'),
            "by_job": present,
        }
    return {
        "targets_by_job": jobs,
        "label_presence": coverage,
        "note": "Presence queries use the up metric series; absence of a label on up means no target in that job carried it at scrape time.",
    }


def collect_rule_eval_failures():
    expr = "sum by (rule_group, rule) (increase(prometheus_rule_evaluation_failures_total[24h]))"
    result, err = prom_query(expr)
    if err:
        return {"error": err}
    rows = []
    for item in result or []:
        metric = item.get("metric") or {}
        try:
            value = float(item.get("value", [None, "0"])[1])
        except (TypeError, ValueError):
            continue
        if abs(value) < 0.001:
            continue
        rows.append({
            "rule_group": safe_name(metric.get("rule_group")) or "<missing>",
            "rule": safe_name(metric.get("rule")) or "<missing>",
            "value": round(value, 3),
        })
    return {
        "window": "24h",
        "nonzero_rows": sorted(rows, key=lambda r: json.dumps(r, sort_keys=True)),
        "nonzero_count": len(rows),
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", default=DEFAULT_OUT)
    args = parser.parse_args()
    result = {
        "ok": True,
        "schema": "aiops-m0-prometheus-readonly-facts/v1",
        "data_classification": "live-readonly-sanitized-prometheus",
        "collected_at_utc": utc_now(),
        "method": "read-only Prometheus HTTP API via kubectl service proxy; sanitized rule health/allowlisted label-presence/PromQL aggregates only; no raw series labels/instances/URLs/Secret values stored",
        "limitations": [
            "Rule lastError text is not stored; only presence/length/keyword flags are recorded.",
            "Job-level label presence is measured on the up metric; per-metric label coverage may differ.",
            "Prometheus retention/remote write topology and owner confirmation are still required to close G-05/G-06.",
        ],
        "rules": collect_rules(),
        "system_load_duplicate_evidence": collect_system_load_facts(),
        "target_label_coverage": collect_target_label_coverage(),
        "rule_evaluation_failures_24h": collect_rule_eval_failures(),
    }
    errors = []
    for key, value in result.items():
        if isinstance(value, dict) and "error" in value:
            errors.append(key)
    # scalar() returns (value, error) tuples; normalize them and record errors.
    def norm_scalar(value):
        if isinstance(value, tuple) and len(value) == 2:
            val, err = value
            if err:
                errors.append("scalar:" + str(err))
            return round(val, 3) if val is not None else {"error": err}
        return value
    for key in list(result["system_load_duplicate_evidence"].keys()):
        result["system_load_duplicate_evidence"][key] = norm_scalar(result["system_load_duplicate_evidence"][key])
    for label, block in result["target_label_coverage"]["label_presence"].items():
        block["total_targets_with_label"] = norm_scalar(block["total_targets_with_label"])
    result["ok"] = not errors
    if errors:
        result["collection_errors"] = sorted(set(errors))
    out_path = pathlib.Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({
        "ok": result["ok"],
        "out": str(out_path),
        "alert_rules": result["rules"].get("alert", {}).get("rule_count"),
        "record_rules": result["rules"].get("record", {}).get("rule_count"),
        "errors": result.get("collection_errors", []),
    }, ensure_ascii=False, indent=2))
    return 0 if result["ok"] else 1


if __name__ == "__main__":
    sys.exit(main())
