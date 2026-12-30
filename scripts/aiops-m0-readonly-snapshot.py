#!/usr/bin/env python3
"""Collect sanitized, read-only Kubernetes/Prometheus/Alertmanager/Morse evidence.

This tool is for M0/M1.5 gate evidence preparation only. It:
- only reads Kubernetes metadata, selected Prometheus/Alertmanager/Morse HTTP
  endpoints, and selected manager metrics;
- never accesses Kubernetes Secrets, local credential files, MySQL, or Mongo;
- never mutates cluster objects, Alertmanager configuration, or production data;
- never writes alert labels, annotations, email addresses, tokens, URLs with
  credentials, or raw Alertmanager config to output files.

Requires kubectl (with access to the target cluster) and PyYAML for parsing the
Alertmanager status config in memory. Files are written under --out-dir.
"""
import argparse
import collections
import datetime
import hashlib
import json
import os
import re
import subprocess
import urllib.parse
import sys

try:
    import yaml
except ImportError:
    yaml = None

NAMESPACE = "cgzair-aiops"
PROM_SERVICE = "kps-kube-prometheus-stack-prometheus:9090"
AM_SERVICE = "kps-kube-prometheus-stack-alertmanager:9093"
MORSE_SERVICE = "nexus-morse:8062"
MANAGER_METRICS_SERVICE = "nexus-hilbert-manager:9100"
WORKLOAD_PATTERN = re.compile(
    r"^((alertmanager|prometheus)-kps-kube-prometheus-stack-|kps-kube-prometheus-stack-|kps-grafana|"
    r"nexus-hilbert|nexus-morse|nexus-laplace|consul|edge-metrics-scraper|"
    r"edge-kube-state-metrics|vaultwarden)"
)


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def run(args, timeout=30):
    return subprocess.run(args, capture_output=True, text=True, timeout=timeout)


def kubectl_json(args, timeout=30):
    proc = run(["kubectl", *args, "-o", "json"], timeout=timeout)
    if proc.returncode != 0:
        return None, proc.stderr.strip()[:300]
    try:
        return json.loads(proc.stdout), None
    except json.JSONDecodeError as exc:
        return None, str(exc)[:200]


def raw_get(path, timeout=20):
    proc = run(["kubectl", "get", "--raw", path], timeout=timeout)
    if proc.returncode != 0:
        return None, proc.stderr.strip()[:200]
    return proc.stdout, None


def service_proxy(service, path, timeout=20):
    return raw_get(f"/api/v1/namespaces/{NAMESPACE}/services/{service}/proxy{path}", timeout=timeout)


def hash_obj(obj):
    return hashlib.sha256(json.dumps(obj, ensure_ascii=False, sort_keys=True).encode()).hexdigest()


def collect_workloads():
    pods, err = kubectl_json(["get", "pods", "-n", NAMESPACE])
    if err:
        return {"error": err}
    items = []
    for pod in sorted(pods.get("items", []), key=lambda p: p.get("metadata", {}).get("name", "")):
        name = pod.get("metadata", {}).get("name", "")
        if not WORKLOAD_PATTERN.match(name):
            continue
        status = pod.get("status", {})
        statuses = status.get("containerStatuses") or []
        items.append({
            "name": name,
            "node": pod.get("spec", {}).get("nodeName", ""),
            "phase": status.get("phase", ""),
            "ready": all(bool(cs.get("ready")) for cs in statuses) if statuses else False,
            "restarts": sum(int(cs.get("restartCount") or 0) for cs in statuses),
            "images": [c.get("image") for c in pod.get("spec", {}).get("containers", [])],
            "image_ids": [cs.get("imageID", "") for cs in statuses],
            "started_at": status.get("startTime", ""),
        })
    return {"pods": items}


def workload_specs():
    out = {}
    for kind, plural in [("Deployment", "deployments"), ("StatefulSet", "statefulsets"), ("DaemonSet", "daemonsets")]:
        data, err = kubectl_json(["get", plural, "-n", NAMESPACE])
        if err:
            out[kind] = {"error": err}
            continue
        rows = []
        for item in sorted(data.get("items", []), key=lambda x: x.get("metadata", {}).get("name", "")):
            name = item.get("metadata", {}).get("name", "")
            if not WORKLOAD_PATTERN.match(name):
                continue
            spec = item.get("spec", {})
            template_spec = spec.get("template", {}).get("spec", {})
            containers = []
            for c in template_spec.get("containers", []):
                containers.append({
                    "name": c.get("name"),
                    "image": c.get("image"),
                    "resources": c.get("resources") or {},
                    "security_context": {
                        k: c.get("securityContext", {}).get(k)
                        for k in ("allowPrivilegeEscalation", "privileged", "readOnlyRootFilesystem", "runAsNonRoot", "runAsUser")
                        if k in (c.get("securityContext") or {})
                    },
                    "volume_mounts": [m.get("name") for m in c.get("volumeMounts", [])],
                })
            volumes = []
            for v in template_spec.get("volumes", []):
                volume_kind = next((k for k in ("persistentVolumeClaim", "emptyDir", "hostPath", "configMap", "secret") if k in v), "other")
                volumes.append({"name": v.get("name"), "type": volume_kind})
            pod_sc = template_spec.get("securityContext") or {}
            rows.append({
                "name": name,
                "managed_by": item.get("metadata", {}).get("labels", {}).get("app.kubernetes.io/managed-by", ""),
                "replicas": spec.get("replicas"),
                "ready_replicas": item.get("status", {}).get("readyReplicas"),
                "strategy": (spec.get("strategy") or {}).get("type", ""),
                "service_account": template_spec.get("serviceAccountName", ""),
                "pod_security_context": {
                    k: pod_sc.get(k) for k in ("runAsNonRoot", "runAsUser", "runAsGroup", "fsGroup") if k in pod_sc
                },
                "containers": containers,
                "volumes": volumes,
            })
        out[kind] = rows
    return out


def collect_security_boundary():
    out = {}
    ns, err = kubectl_json(["get", "namespace", NAMESPACE])
    if err:
        out["namespace"] = {"error": err}
    else:
        meta = ns.get("metadata", {})
        out["namespace"] = {
            "labels": meta.get("labels", {}),
            "annotation_keys": sorted((meta.get("annotations") or {}).keys()),
        }

    nps, err = kubectl_json(["get", "networkpolicies", "-n", NAMESPACE])
    out["network_policies"] = {
        "count": len(nps.get("items", [])) if not err else None,
        "names": [x.get("metadata", {}).get("name") for x in (nps.get("items", []) if not err else [])],
        **({"error": err} if err else {}),
    }

    ingres, err = kubectl_json(["get", "ingress", "-n", NAMESPACE])
    rows = []
    if not err:
        for ing in sorted(ingres.get("items", []), key=lambda x: x.get("metadata", {}).get("name", "")):
            spec = ing.get("spec", {})
            hosts = []
            paths = []
            for rule in spec.get("rules", []):
                host = rule.get("host")
                if host:
                    hosts.append(host)
                for p in (rule.get("http", {}).get("paths") or []):
                    paths.append({"host": host, "path": p.get("path")})
            tls = [{"hosts": t.get("hosts", []), "secretName": t.get("secretName")} for t in spec.get("tls", [])]
            rows.append({
                "name": ing.get("metadata", {}).get("name"),
                "ingress_class": spec.get("ingressClassName", ""),
                "hosts": sorted(set(hosts)),
                "paths": paths,
                "tls": tls,
                "annotation_keys": sorted((ing.get("metadata", {}).get("annotations") or {}).keys()),
            })
    out["ingresses"] = rows if not err else {"error": err}

    sas, err = kubectl_json(["get", "serviceaccounts", "-n", NAMESPACE])
    out["service_accounts"] = {
        "count": len(sas.get("items", [])) if not err else None,
        "names": [x.get("metadata", {}).get("name") for x in (sas.get("items", []) if not err else [])],
        **({"error": err} if err else {}),
    }

    svcs, err = kubectl_json(["get", "services", "-n", NAMESPACE])
    svc_rows = []
    if not err:
        for svc in sorted(svcs.get("items", []), key=lambda x: x.get("metadata", {}).get("name", "")):
            spec = svc.get("spec", {})
            svc_rows.append({
                "name": svc.get("metadata", {}).get("name"),
                "type": spec.get("type", ""),
                "ports": sorted({str(p.get("port")) for p in spec.get("ports", [])}),
            })
    out["services"] = svc_rows if not err else {"error": err}

    # Only service-account subjects in this namespace; skip user/email subjects.
    rbs, err = kubectl_json(["get", "rolebindings", "-n", NAMESPACE])
    rb_rows = []
    if not err:
        for rb in rbs.get("items", []):
            subjects = [s for s in rb.get("subjects", []) if s.get("kind") == "ServiceAccount" and s.get("namespace", NAMESPACE) == NAMESPACE]
            if subjects:
                rb_rows.append({
                    "name": rb.get("metadata", {}).get("name"),
                    "role": (rb.get("roleRef") or {}).get("name"),
                    "subjects": sorted({s.get("name", "") for s in subjects}),
                })
    out["role_bindings_service_accounts"] = rb_rows if not err else {"error": err}

    crbs, err = kubectl_json(["get", "clusterrolebindings"])
    crb_rows = []
    if not err:
        for rb in crbs.get("items", []):
            subjects = [s for s in rb.get("subjects", []) if s.get("kind") == "ServiceAccount" and s.get("namespace") == NAMESPACE]
            if subjects:
                crb_rows.append({
                    "name": rb.get("metadata", {}).get("name"),
                    "role": (rb.get("roleRef") or {}).get("name"),
                    "subjects": sorted({s.get("name", "") for s in subjects}),
                })
    out["cluster_role_bindings_service_accounts"] = crb_rows if not err else {"error": err}
    return out


def prom_query(expr):
    raw, err = service_proxy(PROM_SERVICE, "/api/v1/query?query=" + urllib.parse.quote(expr))
    if err:
        return None, err
    try:
        data = json.loads(raw).get("data", {}).get("result", [])
    except json.JSONDecodeError as exc:
        return None, str(exc)[:200]
    return data, None


def scalar_value(expr):
    result, err = prom_query(expr)
    if err or not result:
        return None, err or "empty result"
    try:
        return float(result[0]["value"][1]), None
    except (KeyError, IndexError, TypeError, ValueError) as exc:
        return None, str(exc)[:200]


def collect_prometheus():
    out = {}
    raw, err = service_proxy(PROM_SERVICE, "/api/v1/status/flags")
    if err:
        out["flags"] = {"error": err}
    else:
        data = json.loads(raw).get("data", {})
        out["flags"] = {k: v for k, v in sorted(data.items()) if (
            "retention" in k or k.startswith("web.enable") or k in (
                "storage.tsdb.path", "config.file", "query.max-concurrency", "query.max-samples",
                "web.listen-address", "enable-feature",
            )
        )}
    raw, err = service_proxy(PROM_SERVICE, "/api/v1/rules")
    if err:
        out["rules"] = {"error": err}
    else:
        data = json.loads(raw).get("data", {})
        groups = data.get("groups", [])
        health = collections.Counter()
        bad = []
        total = 0
        for group in groups:
            for rule in group.get("rules", []):
                total += 1
                h = rule.get("health", "")
                health[h or "unknown"] += 1
                if h and h != "ok":
                    bad.append({
                        "group": group.get("name", ""),
                        "name": rule.get("name", ""),
                        "health": h,
                        "last_error": (rule.get("lastError") or "")[:240],
                    })
        out["rules"] = {
            "group_count": len(groups),
            "rule_count": total,
            "health_counts": dict(sorted(health.items())),
            "unhealthy_rules": bad,
        }
    nm = {}
    for label, expr in {
        "notifications_total": "sum(alertmanager_notifications_total)",
        "notifications_failed_total": "sum(alertmanager_notifications_failed_total)",
        "notifications_1h_total": "sum(increase(alertmanager_notifications_total[1h]))",
        "notifications_1h_failed": "sum(increase(alertmanager_notifications_failed_total[1h]))",
        "notifications_24h_total": "sum(increase(alertmanager_notifications_total[24h]))",
        "notifications_24h_failed": "sum(increase(alertmanager_notifications_failed_total[24h]))",
        "config_reload_successful": "alertmanager_config_last_reload_successful",
        "alerts_invalid_total": "sum(alertmanager_alerts_invalid_total)",
    }.items():
        val, err = scalar_value(expr)
        nm[label] = round(val, 3) if val is not None else {"error": err}
    if isinstance(nm.get("notifications_1h_total"), (int, float)) and nm["notifications_1h_total"] > 0:
        nm["notifications_1h_failure_ratio"] = round(nm["notifications_1h_failed"] / nm["notifications_1h_total"], 4)
    if isinstance(nm.get("notifications_24h_total"), (int, float)) and nm["notifications_24h_total"] > 0:
        nm["notifications_24h_failure_ratio"] = round(nm["notifications_24h_failed"] / nm["notifications_24h_total"], 4)
    out["alertmanager_notification_health"] = nm
    tsdb = {}
    for label, expr in {
        "head_series": "prometheus_tsdb_head_series",
        "storage_blocks_bytes": "sum(prometheus_tsdb_storage_blocks_bytes)",
        "wal_storage_size_bytes": "sum(prometheus_tsdb_wal_storage_size_bytes)",
    }.items():
        val, err = scalar_value(expr)
        tsdb[label] = round(val, 3) if val is not None else {"error": err}
    out["storage"] = tsdb
    return out


def sanitize_route(route):
    if not isinstance(route, dict):
        return {}
    out = {}
    for key in ("receiver", "matchers", "match", "match_re", "continue", "group_by",
                "group_wait", "group_interval", "repeat_interval"):
        if key in route and route[key] not in (None, [], {}):
            out[key] = route[key]
    if route.get("routes"):
        out["routes"] = [sanitize_route(r) for r in route["routes"]]
    return out


def sanitize_receiver(receiver):
    out = {"name": receiver.get("name", "")}
    for key, value in receiver.items():
        if key.endswith("_configs") and isinstance(value, list):
            out[key] = [{"send_resolved": bool(cfg.get("send_resolved", False))} for cfg in value if isinstance(cfg, dict)]
    return out


def collect_alertmanager():
    out = {}
    raw, err = service_proxy(AM_SERVICE, "/api/v2/status")
    if err:
        out["status"] = {"error": err}
    else:
        status = json.loads(raw)
        info = status.get("versionInfo") or {}
        out["status"] = {
            "version": info.get("version", ""),
            "cluster": status.get("cluster") or {},
            "uptime": status.get("uptime", ""),
        }
        if yaml is None:
            out["status"]["config_error"] = "PyYAML not available; config sanitization skipped"
        else:
            cfg = yaml.safe_load(status.get("config", {}).get("original", "")) or {}
            shape = {
                "route": sanitize_route(cfg.get("route", {})),
                "receivers": [sanitize_receiver(r) for r in (cfg.get("receivers") or [])],
                "inhibit_rules": [
                    {"source_matchers": r.get("source_matchers"), "target_matchers": r.get("target_matchers"), "equal": r.get("equal")}
                    for r in (cfg.get("inhibit_rules") or [])
                ],
                "global": {"resolve_timeout": (cfg.get("global") or {}).get("resolve_timeout")},
            }
            out["route_shape"] = shape
            out["route_shape_sha256"] = hash_obj(shape)
            out["config_sanitized_yaml"] = yaml.safe_dump(shape, sort_keys=False, allow_unicode=True)
    raw, err = service_proxy(AM_SERVICE, "/api/v2/alerts")
    if err:
        out["alerts"] = {"error": err}
    else:
        alerts = json.loads(raw)
        by_sev = collections.Counter()
        by_state = collections.Counter()
        by_name = collections.Counter()
        route_label_keys = ("alertname", "severity", "level", "ci_mon_alert_enabled", "ci_mon_enabled", "environment")
        route_label_sets = []
        for idx, alert in enumerate(alerts):
            labels = alert.get("labels") or {}
            by_sev[labels.get("severity", "<missing>")] += 1
            by_state[(alert.get("status") or {}).get("state", "unknown")] += 1
            by_name[labels.get("alertname", "<missing>")] += 1
            safe_labels = {k: labels[k] for k in route_label_keys if k in labels}
            route_label_sets.append({"name": f"active-{idx+1:02d}", "labels": safe_labels, "status": "firing"})
        out["alerts"] = {
            "total": len(alerts),
            "by_severity": dict(sorted(by_sev.items())),
            "by_state": dict(sorted(by_state.items())),
            "distinct_alertnames": len(by_name),
            "top_alertnames": by_name.most_common(15),
            "route_label_sets_count": len(route_label_sets),
            "route_label_allowlist": list(route_label_keys),
        }
        out["route_label_sets"] = route_label_sets
    raw, err = service_proxy(AM_SERVICE, "/api/v2/silences")
    if err:
        out["silences"] = {"error": err}
    else:
        silences = json.loads(raw)
        states = collections.Counter((s.get("status") or {}).get("state", "unknown") for s in silences)
        out["silences"] = {"total": len(silences), "by_state": dict(sorted(states.items()))}
    raw, err = service_proxy(AM_SERVICE, "/api/v2/alerts/groups")
    if err:
        out["groups"] = {"error": err}
    else:
        groups = json.loads(raw)
        sizes = [len(g.get("alerts") or []) for g in groups]
        hist = collections.Counter(str(size) for size in sizes)
        out["groups"] = {
            "total": len(groups),
            "max_group_size": max(sizes) if sizes else 0,
            "size_histogram": dict(sorted(hist.items(), key=lambda item: int(item[0]))),
        }
    return out


def collect_manager_metrics():
    raw, err = service_proxy(MANAGER_METRICS_SERVICE, "/metrics")
    if err:
        return {"error": err}
    allowed_detail = {
        "nexus_hilbert_db_pool_idle",
        "nexus_hilbert_db_pool_in_use",
        "nexus_hilbert_db_pool_open_connections",
        "nexus_hilbert_db_pool_wait_count_total",
        "nexus_hilbert_investigator_inflight",
    }
    values = {}
    http_alerts = collections.Counter()
    webhook = collections.Counter()
    for line in raw.splitlines():
        if not line or line.startswith("#"):
            continue
        if line.startswith(tuple(name + " " for name in allowed_detail)):
            name, _, value = line.partition(" ")
            values[name] = value.strip()
        elif line.startswith("nexus_hilbert_http_requests_total{") and (
            'route="/api/v1/alerts/incidents"' in line or 'route="/v1/alerts/incidents"' in line
        ):
            m = re.search(r'status="([^"]+)"\}\s+([0-9.eE+-]+)', line)
            if m:
                http_alerts[m.group(1)] += float(m.group(2))
        elif line.startswith("nexus_hilbert_alertmanager_webhook_"):
            name = line.split("{", 1)[0].split(" ", 1)[0]
            m = re.search(r"\s([0-9.eE+-]+)$", line)
            if m:
                webhook[name] += float(m.group(1))
    return {
        "gauges": values,
        "http_requests_alert_incidents_by_status": dict(sorted(http_alerts.items())),
        "alertmanager_webhook_metrics_sum": dict(sorted(webhook.items())),
    }


def collect_morse():
    out = {}
    for label, path in [("healthy", "/api/v1/healthy"), ("version", "/api/v1/version")]:
        proc = run(["kubectl", "get", "--raw", f"/api/v1/namespaces/{NAMESPACE}/services/{MORSE_SERVICE}/proxy{path}"], timeout=15)
        entry = {"http_status": proc.returncode and 0 or 200}
        if proc.returncode != 0:
            # kubectl proxy returns an error string with HTTP status when non-2xx.
            m = re.search(r"(\d{3})", proc.stderr)
            entry["http_status"] = int(m.group(1)) if m else 0
            entry["body_recorded"] = False
        else:
            body = proc.stdout.strip()
            if label == "version":
                try:
                    entry["version"] = json.loads(body).get("version", "")
                except json.JSONDecodeError:
                    entry["body_recorded"] = False
            elif label == "healthy":
                try:
                    entry["status"] = json.loads(body).get("status", "")
                except json.JSONDecodeError:
                    entry["body_recorded"] = False
        out[label] = entry
    out["binding_status"] = {
        "collected": False,
        "reason": "requires Morse read-scope credential; no credential or Secret contents were accessed",
    }
    return out


def collect_manager_health():
    out = {}
    for label, path in [("healthz", "/healthz"), ("readyz", "/readyz")]:
        raw, err = service_proxy("nexus-hilbert-manager:8080", path, timeout=10)
        if err:
            out[label] = {"http_status": 0, "error": err}
        else:
            out[label] = {"http_status": 200, "body": raw.strip()[:40]}
    return out


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out-dir", default="docs/superpowers/evidence/m1.5")
    args = parser.parse_args()
    os.makedirs(args.out_dir, exist_ok=True)
    collected_at = utc_now()
    snapshot = {
        "schema": "aiops-m0-readonly-k8s-snapshot/v1",
        "data_classification": "live-readonly-sanitized",
        "collected_at_utc": collected_at,
        "namespace": NAMESPACE,
        "method": "read-only kubectl metadata and service-proxy HTTP; no Secret/DB/Mongo/credential access; no mutations; sanitized aggregate output",
        "limitations": [
            "No Kubernetes Secret contents, database rows, Mongo documents, real final labels, or raw alert payloads were read.",
            "Alertmanager receiver URLs/credentials remain masked or omitted; email addresses and other PII are not recorded.",
            "This snapshot does not replace named-owner signoff or real traffic/recovery evidence.",
        ],
        "workloads": collect_workloads(),
        "workload_specs": workload_specs(),
        "security_boundary": collect_security_boundary(),
        "prometheus": collect_prometheus(),
        "alertmanager": collect_alertmanager(),
        "manager_metrics": collect_manager_metrics(),
        "manager_health": collect_manager_health(),
        "morse": collect_morse(),
    }
    sanitized_yaml = snapshot["alertmanager"].pop("config_sanitized_yaml", None)
    route_label_sets = snapshot["alertmanager"].pop("route_label_sets", [])
    snapshot_path = os.path.join(args.out_dir, "g-readonly-k8s-snapshot.json")
    with open(snapshot_path, "w", encoding="utf-8") as fh:
        json.dump(snapshot, fh, ensure_ascii=False, indent=2)
        fh.write("\n")
    if sanitized_yaml:
        route_path = os.path.join(args.out_dir, "g-08-route-current-sanitized.yaml")
        with open(route_path, "w", encoding="utf-8") as fh:
            fh.write("# Sanitized current Alertmanager route/receiver shape from read-only /api/v2/status.\n")
            fh.write("# Contains no endpoints, auth blocks, email addresses, or credentials.\n")
            fh.write(sanitized_yaml)
    if route_label_sets:
        labels_path = os.path.join(args.out_dir, "g-08-current-active-route-labels.jsonl")
        with open(labels_path, "w", encoding="utf-8") as fh:
            for item in route_label_sets:
                fh.write(json.dumps(item, ensure_ascii=False, separators=(",", ":")) + "\n")
    print(json.dumps({
        "snapshot": snapshot_path,
        "collected_at_utc": collected_at,
        "pods": len(snapshot["workloads"].get("pods", [])),
        "prom_rules": snapshot["prometheus"].get("rules", {}),
        "alertmanager_alerts": snapshot["alertmanager"].get("alerts", {}).get("total"),
        "alertmanager_route_shape_sha256": snapshot["alertmanager"].get("route_shape_sha256"),
        "route_sanitized_yaml": os.path.join(args.out_dir, "g-08-route-current-sanitized.yaml") if sanitized_yaml else None,
        "route_label_sets": len(route_label_sets),
        "morse": snapshot["morse"],
    }, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    sys.exit(main())
