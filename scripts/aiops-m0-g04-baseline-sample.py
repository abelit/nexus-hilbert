#!/usr/bin/env python3
"""Collect sanitized, read-only G-04 normal-state baseline samples.

Each invocation captures one point-in-time sample and appends it to the
baseline evidence JSON. The script:
- reads Prometheus/Alertmanager notification aggregates and low-cardinality
  integration/reason sums through `kubectl get --raw` service proxy;
- aggregates Morse log categories and delivery summary counts from
  `kubectl logs --since-time` in memory (never stores raw log lines, alert
  payloads, emails, names, or tokens);
- reads public Morse health/version endpoints through service proxy;
- optionally merges an already-collected sanitized Mongo snapshot and/or
  Morse binding-status snapshot (no credentials are read by this script).

It never modifies cluster objects, Alertmanager routes, production data, or
sends notifications. It never closes G-04 automatically: after the minimum
window the status becomes pending named sign-off.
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
MORSE_SERVICE = "nexus-morse:8062"
DEFAULT_OUT = "docs/superpowers/evidence/m1.5/g-04-normal-state-baseline-24-72h.json"
SCHEMA = "aiops-m0-g04-normal-state-baseline/v1"

LOG_PATTERNS = {
    "binding_sync_fetch_failed": "binding sync fetch failed",
    "binding_sync_save_lkg_failed": "binding sync failed to save LKG",
    "binding_sync_unexpected_error": "binding sync unexpected error",
    "binding_sync_rejected_snapshot": "binding sync rejected snapshot",
    "binding_sync_load_lkg_failed": "failed to load binding LKG",
    "timeout_mentions": "timeout",
    "yida_create_failed": "创建宜搭流程实例失败",
    "save_to_db_failed": "保存数据到数据库失败",
    "unique_index_create_failed": "唯一索引创建失败",
    "unique_index_missing": "唯一索引在磁盘上不存在",
    "mongo_index_skip_unreachable": "跳过索引创建：无法连接 MongoDB",
    "index_readback_failed": "唯一索引读回校验失败",
    "index_check_completed": "索引检查完成",
    "yida_existing_fired_skipped": "的宜搭投递已存在，跳过建单",
    "yida_existing_resolved_skipped": "的恢复投递已存在，跳过",
    "yida_resolved_missing_instance": "无宜搭实例，恢复通知未发送",
    "yida_update_error": "宜搭更新异常",
    "yida_create_alert_error": "宜搭建单异常",
    "truncated_alerts_warning": "Alertmanager 截断了",
    "dingtalk_send_failed": "发送钉钉机器人消息失败",
    "dingtalk_bot_send_failed": "钉钉机器人发送失败",
    "dingtalk_send_success": "发送成功",
}

DB_SAVE_OK_RE = re.compile(r"保存告警到 alert_instances 完成，共 (\d+) 条")
HTTP_POST_ROUTE_PATTERNS = {
    "blackhole": re.compile(r"POST /api/v1/webhook/dingtalk/blackhole(?:[ ?\"]|$)"),
    "database_alerts": re.compile(r"POST /api/v1/webhook/dingtalk/database/alerts(?:[ ?\"]|$)"),
    "yida_instances": re.compile(r"POST /api/v1/webhook/dingtalk/yida/instances(?:/[^\s\"]*)?(?:[ ?\"]|$)"),
    "bindings_status": re.compile(r"GET /api/v1/webhook/dingtalk/yida/bindings/status(?:[ ?\"]|$)"),
    "webhook_other": re.compile(r"POST /api/v1/webhook/"),
}
HTTP_STATUS_RE = re.compile(r"HTTP/1\.1\" (\d{3})")
YIDA_PROCESS_OK_RE = re.compile(r"流程实例处理完成，firing 投递数:\s*(\d+)，resolved 更新数量:\s*(\d+)")


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def parse_utc(value):
    text = str(value).strip()
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    dt = datetime.datetime.fromisoformat(text)
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=datetime.timezone.utc)
    return dt.astimezone(datetime.timezone.utc)


def iso_utc(dt):
    return dt.astimezone(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def aggregate_morse_logs(lines):
    """Aggregate only counts/sums; raw lines are never returned or stored."""
    counts = {key: 0 for key in LOG_PATTERNS}
    counts["binding_sync_save_lkg_failed_timeout"] = 0
    delivery = {
        "db_save_ok_batches": 0,
        "db_save_ok_alerts_sum": 0,
        "yida_process_ok_batches": 0,
        "yida_firing_delivered_sum": 0,
        "yida_resolved_updated_sum": 0,
    }
    http_post_routes = {key: 0 for key in HTTP_POST_ROUTE_PATTERNS}
    http_status_classes = {"2xx": 0, "3xx": 0, "4xx": 0, "5xx": 0, "other": 0}
    total = 0
    for line in lines:
        total += 1
        low = line.lower()
        matched_specific_route = False
        for key, pattern in HTTP_POST_ROUTE_PATTERNS.items():
            if key == "webhook_other":
                continue
            if pattern.search(line):
                http_post_routes[key] += 1
                matched_specific_route = True
        if not matched_specific_route and HTTP_POST_ROUTE_PATTERNS["webhook_other"].search(line):
            http_post_routes["webhook_other"] += 1
        status_match = HTTP_STATUS_RE.search(line)
        if status_match:
            code = int(status_match.group(1))
            cls = f"{code // 100}xx"
            http_status_classes[cls if cls in http_status_classes else "other"] += 1
        for key, needle in LOG_PATTERNS.items():
            if needle.lower() in low:
                counts[key] += 1
        if "binding sync failed to save lkg" in low and "timeout" in low:
            counts["binding_sync_save_lkg_failed_timeout"] += 1
        match = DB_SAVE_OK_RE.search(line)
        if match:
            delivery["db_save_ok_batches"] += 1
            delivery["db_save_ok_alerts_sum"] += int(match.group(1))
        match = YIDA_PROCESS_OK_RE.search(line)
        if match:
            delivery["yida_process_ok_batches"] += 1
            delivery["yida_firing_delivered_sum"] += int(match.group(1))
            delivery["yida_resolved_updated_sum"] += int(match.group(2))
    delivery["yida_existing_fired_skipped"] = counts["yida_existing_fired_skipped"]
    delivery["yida_existing_resolved_skipped"] = counts["yida_existing_resolved_skipped"]
    delivery["yida_resolved_missing_instance"] = counts["yida_resolved_missing_instance"]
    return {
        "total_log_lines": total,
        "counts": dict(sorted(counts.items())),
        "http_post_routes": http_post_routes,
        "http_status_classes": http_status_classes,
        "delivery_summary": delivery,
        "raw_logs_stored": False,
    }


def evaluate_window(baseline_start_utc, sample_time_utc, min_hours, max_hours, post_baseline_failed_samples):
    start = parse_utc(baseline_start_utc)
    end = parse_utc(sample_time_utc)
    elapsed_seconds = max(0.0, (end - start).total_seconds())
    elapsed_hours = round(elapsed_seconds / 3600.0, 4)
    min_met = elapsed_seconds >= float(min_hours) * 3600.0
    within_target = elapsed_seconds <= float(max_hours) * 3600.0
    if not min_met:
        gate_status = "collecting"
    else:
        gate_status = "window_met_pending_signoff"
    scan_available = isinstance(post_baseline_failed_samples, int) and post_baseline_failed_samples >= 0
    failed_samples = int(post_baseline_failed_samples) if scan_available else None
    return {
        "elapsed_seconds": round(elapsed_seconds, 3),
        "elapsed_hours": elapsed_hours,
        "min_window_hours": float(min_hours),
        "max_window_hours": float(max_hours),
        "min_window_hours_met": min_met,
        "within_target_window": within_target,
        "over_target_window": not within_target,
        "failure_scan_available": scan_available,
        "post_baseline_failed_samples": failed_samples,
        "post_baseline_failure_free_from_prom_scan": (failed_samples == 0) if scan_available else None,
        "gate_status": gate_status,
        "gate_closed": False,
        "note": "Window status is informational; G-04 requires named owner review and sign-off.",
    }


def run_cmd(args, timeout=30):
    return subprocess.run(args, capture_output=True, text=True, timeout=timeout)


def prom_query(expr):
    path = (
        f"/api/v1/namespaces/{NAMESPACE}/services/{PROM_SERVICE}/proxy/api/v1/query?query="
        + urllib.parse.quote(expr)
    )
    proc = run_cmd(["kubectl", "get", "--raw", path], timeout=25)
    if proc.returncode != 0:
        return None, (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl raw query failed")[:200]
    try:
        return json.loads(proc.stdout).get("data", {}).get("result", []), None
    except json.JSONDecodeError as exc:
        return None, str(exc)[:150]


def prom_query_range(expr, start_epoch, end_epoch, step=60):
    path = (
        f"/api/v1/namespaces/{NAMESPACE}/services/{PROM_SERVICE}/proxy/api/v1/query_range?query="
        + urllib.parse.quote(expr)
        + f"&start={int(start_epoch)}&end={int(end_epoch)}&step={int(step)}"
    )
    proc = run_cmd(["kubectl", "get", "--raw", path], timeout=30)
    if proc.returncode != 0:
        return None, (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl raw range query failed")[:200]
    try:
        return json.loads(proc.stdout).get("data", {}).get("result", []), None
    except json.JSONDecodeError as exc:
        return None, str(exc)[:150]


def scalar(expr):
    result, err = prom_query(expr)
    if err or not result:
        return None, err or "empty result"
    try:
        return float(result[0]["value"][1]), None
    except (KeyError, IndexError, TypeError, ValueError) as exc:
        return None, str(exc)[:150]


def _metric_map(result, label_keys):
    rows = []
    for item in result or []:
        metric = item.get("metric") or {}
        try:
            value = float(item.get("value", [None, "0"])[1])
        except (TypeError, ValueError):
            continue
        if abs(value) < 0.001:
            continue
        row = {key: metric.get(key) for key in label_keys}
        row["value"] = round(value, 3)
        rows.append(row)
    return sorted(rows, key=lambda r: json.dumps(r, sort_keys=True))


def collect_alertmanager(baseline_start, now):
    window_seconds = max(60, int((now - baseline_start).total_seconds()))
    window_capped = min(window_seconds, 72 * 3600)
    out = {
        "window_seconds_since_baseline": window_seconds,
        "prom_query_window_seconds": window_capped,
        "window_capped_at_72h": window_seconds > window_capped,
        "raw_totals": {},
        "since_baseline": {},
    }
    for key, expr in {
        "notifications_total": "sum(alertmanager_notifications_total)",
        "notifications_failed_total": "sum(alertmanager_notifications_failed_total)",
        "alerts_received_total": "sum(alertmanager_alerts_received_total)",
        "alerts_invalid_total": "sum(alertmanager_alerts_invalid_total)",
        "config_reload_successful": "min(alertmanager_config_last_reload_successful)",
    }.items():
        value, err = scalar(expr)
        out["raw_totals"][key] = round(value, 3) if value is not None else {"error": err}
    duration = f"{window_capped}s"
    for key, expr in {
        "notifications_total": f"sum(increase(alertmanager_notifications_total[{duration}]))",
        "notifications_failed_total": f"sum(increase(alertmanager_notifications_failed_total[{duration}]))",
        "alerts_received_total": f"sum(increase(alertmanager_alerts_received_total[{duration}]))",
        "alerts_invalid_total": f"sum(increase(alertmanager_alerts_invalid_total[{duration}]))",
    }.items():
        value, err = scalar(expr)
        out["since_baseline"][key] = round(value, 3) if value is not None else {"error": err}
    total = out["since_baseline"].get("notifications_total")
    failed = out["since_baseline"].get("notifications_failed_total")
    if isinstance(total, (int, float)) and total > 0 and isinstance(failed, (int, float)):
        out["since_baseline"]["notifications_failure_ratio"] = round(failed / total, 6)
    result, err = prom_query(
        f"sum by (integration) (increase(alertmanager_notifications_total[{duration}]))"
    )
    out["since_baseline_by_integration"] = _metric_map(result, ["integration"]) if not err else {"error": err}
    result, err = prom_query(
        f"sum by (integration, reason) (increase(alertmanager_notifications_failed_total[{duration}]))"
    )
    out["since_baseline_failed_by_integration_reason"] = _metric_map(result, ["integration", "reason"]) if not err else {"error": err}

    # Scan 1-minute failure increase buckets strictly after baseline_start.
    scan_start = baseline_start + datetime.timedelta(seconds=60)
    out["failure_scan"] = {
        "start_utc": iso_utc(scan_start),
        "end_utc": iso_utc(now),
        "step_seconds": 60,
    }
    if scan_start < now:
        result, err = prom_query_range("sum(increase(alertmanager_notifications_failed_total[1m]))", scan_start.timestamp(), now.timestamp(), 60)
        if err:
            out["failure_scan"]["error"] = err
            out["failure_scan"]["nonzero_minute_buckets"] = None
            out["failure_scan"]["samples_checked"] = 0
        else:
            vals = []
            for series in result or []:
                for t, v in series.get("values") or []:
                    try:
                        vals.append((float(t), float(v)))
                    except (TypeError, ValueError):
                        continue
            nonzero = [(t, v) for t, v in vals if abs(v) > 0.001]
            out["failure_scan"]["samples_checked"] = len(vals)
            out["failure_scan"]["nonzero_minute_buckets"] = len(nonzero)
            out["failure_scan"]["last_nonzero_bucket_utc"] = (
                iso_utc(datetime.datetime.fromtimestamp(nonzero[-1][0], datetime.timezone.utc)) if nonzero else None
            )
            out["failure_scan"]["max_failed_increase_value"] = round(max((v for _, v in vals), default=0.0), 3)
    else:
        out["failure_scan"]["samples_checked"] = 0
        out["failure_scan"]["nonzero_minute_buckets"] = 0
        out["failure_scan"]["last_nonzero_bucket_utc"] = None
        out["failure_scan"]["note"] = "less than one minute elapsed since baseline_start"
    return out


def collect_morse_http():
    out = {"healthy": {}, "version": {}}
    for key, path in (("healthy", "/api/v1/healthy"), ("version", "/api/v1/version")):
        raw_path = f"/api/v1/namespaces/{NAMESPACE}/services/{MORSE_SERVICE}/proxy{path}"
        proc = run_cmd(["kubectl", "get", "--raw", raw_path], timeout=20)
        if proc.returncode != 0:
            out[key] = {"error": (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl raw request failed")[:180]}
            continue
        try:
            body = json.loads(proc.stdout)
        except json.JSONDecodeError:
            out[key] = {"error": "non_json_response"}
            continue
        if key == "healthy":
            out[key] = {"http_ok": True, "status": body.get("status") if isinstance(body, dict) else None}
        else:
            out[key] = {"http_ok": True, "version": body.get("version") if isinstance(body, dict) else None}
    return out


def collect_morse_logs(since_time):
    proc = run_cmd(
        ["kubectl", "logs", "-n", NAMESPACE, "deploy/nexus-morse", f"--since-time={since_time}"],
        timeout=180,
    )
    if proc.returncode != 0:
        err = proc.stderr.strip().splitlines()[-1][:180] if proc.stderr.strip() else "kubectl logs failed"
        return {"error": err, "window_since_time_utc": since_time, "raw_logs_stored": False}
    result = aggregate_morse_logs(proc.stdout.splitlines())
    result["window_since_time_utc"] = since_time
    return result


def summarize_mongo_snapshot(path):
    if not path:
        return None
    try:
        snap = json.loads(pathlib.Path(path).read_text(encoding="utf-8"))
    except Exception as exc:
        return {"source_path": str(path), "error": type(exc).__name__}
    alerts = snap.get("alert_instances") or {}
    binding = snap.get("binding_cache") or {}
    return {
        "source_path": str(path),
        "ok": snap.get("ok"),
        "schema": snap.get("schema"),
        "collected_at_utc": snap.get("collected_at_utc"),
        "server_version": snap.get("server_version"),
        "database": snap.get("database"),
        "alert_instances": {
            "document_count": alerts.get("document_count"),
            "missing_or_empty_alert_id_count": alerts.get("missing_or_empty_alert_id_count"),
            "duplicate_alert_id_groups": alerts.get("duplicate_alert_id_groups"),
            "status_counts": alerts.get("status_counts"),
            "source_counts_or_null": alerts.get("source_counts_or_null"),
            "created_at_min": alerts.get("created_at_min"),
            "created_at_max": alerts.get("created_at_max"),
        },
        "binding_cache": {
            "snapshot_present": binding.get("snapshot_present"),
            "revision": binding.get("revision"),
            "initialized": binding.get("initialized"),
            "fetched_at": binding.get("fetched_at"),
            "bindings": binding.get("bindings"),
        },
    }


def summarize_binding_status_snapshot(path):
    if not path:
        return None
    try:
        snap = json.loads(pathlib.Path(path).read_text(encoding="utf-8"))
    except Exception as exc:
        return {"source_path": str(path), "error": type(exc).__name__}
    parity = snap.get("parity") if isinstance(snap.get("parity"), dict) else {}
    return {
        "source_path": str(path),
        "ok": snap.get("ok"),
        "captured_at_utc": snap.get("captured_at_utc"),
        "http_status": snap.get("http_status"),
        "data": snap.get("data"),
        "parity_summary": {
            "metadata_parity_ok": parity.get("metadata_parity_ok"),
            "source_synced": parity.get("source_synced"),
            "mismatches": parity.get("mismatches"),
            "notes": parity.get("notes"),
            "gate_closed": parity.get("gate_closed"),
        } if parity else None,
    }


def build_summary(doc, min_hours, max_hours):
    samples = doc.get("samples") or []
    baseline_start = doc.get("baseline_start_utc")
    if not samples:
        return {}
    latest = samples[-1]
    am = latest.get("alertmanager") or {}
    scan = (am.get("failure_scan") or {})
    nonzero = scan.get("nonzero_minute_buckets")
    failed_samples = nonzero if isinstance(nonzero, int) else None
    window = evaluate_window(baseline_start, latest.get("sample_time_utc"), min_hours, max_hours, failed_samples)
    latest_with_mongo = next((s for s in reversed(samples) if s.get("mongo")), None)
    latest_with_status = next((s for s in reversed(samples) if s.get("binding_status")), None)
    mongo = (latest_with_mongo or {}).get("mongo") or {}
    binding_status = (latest_with_status or {}).get("binding_status") or {}
    return {
        "sample_count": len(samples),
        "baseline_start_utc": baseline_start,
        "first_sample_utc": samples[0].get("sample_time_utc"),
        "latest_sample_utc": latest.get("sample_time_utc"),
        **window,
        "latest_notifications_failed_increase": (am.get("since_baseline") or {}).get("notifications_failed_total"),
        "latest_notifications_total_increase": (am.get("since_baseline") or {}).get("notifications_total"),
        "latest_notifications_failure_ratio": (am.get("since_baseline") or {}).get("notifications_failure_ratio"),
        "latest_mongo_document_count": (mongo.get("alert_instances") or {}).get("document_count") if mongo else None,
        "latest_mongo_lkg_fetched_at": (mongo.get("binding_cache") or {}).get("fetched_at") if mongo else None,
        "latest_binding_status_source": (binding_status.get("data") or {}).get("source") if binding_status else None,
        "latest_binding_status_parity_ok": (binding_status.get("parity_summary") or {}).get("metadata_parity_ok") if binding_status else None,
    }


def main():
    parser = argparse.ArgumentParser(description="Collect a sanitized read-only G-04 baseline sample")
    parser.add_argument("--baseline-start", required=True, help="UTC RFC3339 baseline start, e.g. 2026-12-30T02:47:07Z")
    parser.add_argument("--out", default=DEFAULT_OUT)
    parser.add_argument("--min-hours", type=float, default=24.0)
    parser.add_argument("--max-hours", type=float, default=72.0)
    parser.add_argument("--logs-since-time", default="")
    parser.add_argument("--mongo-snapshot", default="")
    parser.add_argument("--binding-status-snapshot", default="")
    parser.add_argument("--skip-logs", action="store_true")
    args = parser.parse_args()

    now = datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0)
    baseline_start = parse_utc(args.baseline_start)
    if baseline_start > now:
        print(json.dumps({"ok": False, "error": "baseline_start_in_future", "captured_at_utc": iso_utc(now)}, ensure_ascii=False))
        return 2
    logs_since = args.logs_since_time or iso_utc(baseline_start)
    sample = {
        "sample_time_utc": iso_utc(now),
        "elapsed_seconds_since_baseline": round((now - baseline_start).total_seconds(), 3),
        "alertmanager": collect_alertmanager(baseline_start, now),
        "morse_http": collect_morse_http(),
        "morse_logs": {"skipped": True, "raw_logs_stored": False} if args.skip_logs else collect_morse_logs(logs_since),
        "mongo": summarize_mongo_snapshot(args.mongo_snapshot),
        "binding_status": summarize_binding_status_snapshot(args.binding_status_snapshot),
        "raw_logs_stored": False,
        "credentials_read_by_collector": False,
    }

    out_path = pathlib.Path(args.out)
    doc = None
    if out_path.exists():
        try:
            existing = json.loads(out_path.read_text(encoding="utf-8"))
            if existing.get("schema") == SCHEMA:
                doc = existing
        except Exception:
            doc = None
    if doc is None:
        doc = {
            "schema": SCHEMA,
            "data_classification": "live-readonly-sanitized-baseline",
            "method": "read-only Prometheus/Alertmanager metric aggregates through kubectl service proxy, in-memory Morse log category aggregation, public Morse health/version, optional sanitized Mongo/binding-status snapshots; no writes, no raw logs/PII/credentials",
            "baseline_start_utc": iso_utc(baseline_start),
            "created_at_utc": iso_utc(now),
            "samples": [],
        }
    samples = [s for s in doc.get("samples", []) if s.get("sample_time_utc") != sample["sample_time_utc"]]
    samples.append(sample)
    samples.sort(key=lambda s: s.get("sample_time_utc") or "")
    doc["samples"] = samples
    doc["updated_at_utc"] = iso_utc(now)
    doc["baseline_start_utc"] = iso_utc(baseline_start)
    summary = build_summary(doc, args.min_hours, args.max_hours)
    doc["summary"] = summary
    doc["status"] = summary.get("gate_status", "collecting")
    doc["gate_closed"] = False
    doc["limitations"] = [
        "This file records sanitized aggregates only; raw logs, alert labels, payloads, PII, credentials, and URLs are never stored.",
        "Morse logs are limited by the current pod log retention window; repeated samples are required for a 24-72h baseline.",
        "G-04 requires named owner review and sign-off; this script never closes the gate.",
    ]
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(doc, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"ok": True, "out": str(out_path), "summary": summary}, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
